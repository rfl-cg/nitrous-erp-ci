package estoque

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/antecipacao"
	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/observ"
)

// AntecipacaoCompra é o ICMS de antecipação parcial da compra (X-58, Lei 7.014/96, art. 12-A) e a conta do mês em que ele é pago.
type AntecipacaoCompra struct {
	Aplicavel       bool   `json:"aplicavel"`
	Motivo          string `json:"motivo,omitempty" doc:"Por que não há antecipação, quando aplicavel é falso"`
	UFOrigem        string `json:"uf_origem"`
	Base            string `json:"base" doc:"Mercadorias sujeitas (documento de aquisição, art. 23, III)" sensivel:"custo"`
	AliquotaInterna string `json:"aliquota_interna"`
	ICMSDestacado   string `json:"icms_destacado" doc:"Imposto do documento de aquisição, deduzido" sensivel:"custo"`
	Apurado         string `json:"apurado" sensivel:"custo"`
	ReducaoPct      string `json:"reducao_pct" doc:"Redução de ME/EPP do Simples que paga no prazo"`
	Devido          string `json:"devido" doc:"Valor a pagar nesta compra: com a redução de ME/EPP, válida apenas se paga até o vencimento" sensivel:"custo"`
	Estimado        bool   `json:"estimado" doc:"O ICMS destacado não veio do XML da compra (vICMS): foi estimado pela alíquota interestadual padrão da UF do fornecedor"`
	Competencia     string `json:"competencia" doc:"Mês da entrada (AAAA-MM)"`
	Vencimento      string `json:"vencimento"`
	CodigoReceita   string `json:"codigo_receita" doc:"Código de receita do DAE"`
	TotalDoMes      string `json:"total_do_mes" doc:"Soma das antecipações das compras da loja no mês: é o valor da conta a pagar" sensivel:"custo"`
	BaseLegal       string `json:"base_legal"`
}

var espacoAntecipacao = uuid.MustParse("6b0d3a54-5f58-4c5e-9d52-0c58a1d00c58")

func idContaAntecipacao(loja uuid.UUID, competencia time.Time) uuid.UUID {
	return uuid.NewSHA1(espacoAntecipacao, []byte(loja.String()+"|"+competencia.Format("2006-01")))
}

type regraGrupoJSON struct {
	UFs  []string `json:"ufs"`
	ICMS struct {
		Situacao string `json:"situacao"`
	} `json:"icms"`
}

// situacaoSaidaDoItem acha a situação tributária de saída do produto no grupo de tributação da regra fiscal de venda que vale para ele, a própria ou a do grupo de produtos ("" = sem grupo).
func situacaoSaidaDoItem(ctx context.Context, tx pgx.Tx, itemID uuid.UUID, ufLoja string) (situacao string, origem int, err error) {
	var regras []byte
	var og *int16
	if err = tx.QueryRow(ctx, `SELECT `+itens.RegrasFiscaisEfetivasSQL("i")+`, i.origem FROM itens i WHERE i.id = $1`, itemID).Scan(&regras, &og); err != nil {
		return "", 0, err
	}
	if og != nil {
		origem = int(*og)
	}
	var lista []itens.RegraFiscal
	if err = db.DecodificarJSON(regras, &lista, "itens.regras_fiscais"); err != nil {
		return "", origem, err
	}
	grupo, err := grupoDaSaida(ctx, tx, lista)
	if err != nil {
		return "", origem, err
	}
	if grupo == "" {
		return "", origem, nil
	}
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT regras FROM fiscal_grupos WHERE lower(nome) = lower($1)`, strings.TrimSpace(grupo)).Scan(&raw)
	if err == pgx.ErrNoRows {
		return "", origem, nil
	}
	if err != nil {
		return "", origem, err
	}
	var rs []regraGrupoJSON
	if err = db.DecodificarJSON(raw, &rs, "fiscal_grupos.regras"); err != nil {
		return "", origem, err
	}
	for _, r := range rs {
		if len(r.UFs) == 0 || containsFold(r.UFs, ufLoja) {
			return r.ICMS.Situacao, origem, nil
		}
	}
	if len(rs) > 0 {
		return rs[0].ICMS.Situacao, origem, nil
	}
	return "", origem, nil
}

// grupoDaSaida é o grupo de tributação com que o produto deve sair. A compra não tem natureza de operação, então vale a regra geral
// ou, sem ela, a segmentada para uma natureza de venda cadastrada: regra só de transferência ou devolução não decide a antecipação.
func grupoDaSaida(ctx context.Context, tx pgx.Tx, regras []itens.RegraFiscal) (string, error) {
	regras = slices.DeleteFunc(regras, func(r itens.RegraFiscal) bool { return r.GrupoTributacao == "" })
	var vendas []string
	if len(regras) > 0 && itens.RegraDaNatureza(regras, "") == nil {
		rows, err := tx.Query(ctx, `SELECT nome, cfop_interno FROM fiscal_naturezas`)
		if err != nil {
			return "", err
		}
		var nome, cfop string
		if _, err := pgx.ForEachRow(rows, []any{&nome, &cfop}, func() error {
			if itens.CFOPDeVenda(cfop) {
				vendas = append(vendas, nome)
			}
			return nil
		}); err != nil {
			return "", err
		}
	}
	if r := itens.RegraDeVenda(regras, vendas); r != nil {
		return r.GrupoTributacao, nil
	}
	return "", nil
}

func containsFold(l []string, v string) bool {
	for _, x := range l {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

var (
	reGrupoICMSXML = regexp.MustCompile(`(?s)<ICMS>(.*?)</ICMS>`)
	reVICMSXML     = regexp.MustCompile(`<vICMS>([0-9.]+)</vICMS>`)
)

type icmsLinhaXML struct{ vICMS, vProd decimal.Decimal }

// icmsDasLinhasDoXML lê o ICMS próprio destacado (vICMS) de cada linha da NF-e de aquisição. Fornecedor do Simples (CSOSN) e
// CST sem imposto próprio (40, 41, 60...) não têm vICMS: destacado zero, que é o valor real do documento.
func icmsDasLinhasDoXML(xml string) map[int]icmsLinhaXML {
	out := map[int]icmsLinhaXML{}
	if strings.TrimSpace(xml) == "" {
		return out
	}
	nfe, err := lerNFeCompra([]byte(xml))
	if err != nil {
		return out
	}
	for _, d := range nfe.InfNFe.Det {
		g := reGrupoICMSXML.FindSubmatch(d.Imposto.Inner)
		if g == nil {
			continue
		}
		l := icmsLinhaXML{vProd: num.DecOuZero(d.Prod.VProd)}
		if m := reVICMSXML.FindSubmatch(g[1]); m != nil {
			l.vICMS = num.DecOuZero(string(m[1]))
		}
		nItem, _ := nfexml.Int(d.NItem) // já conferido em lerNFeCompra
		out[nItem] = l
	}
	return out
}

// calcularAntecipacao monta a entrada do cálculo a partir da compra: UF da loja e do fornecedor, itens para revenda e a situação
// tributária de saída de cada um (ST encerrada, isento e não tributado ficam de fora, art. 12-A, § 1º).
func calcularAntecipacao(ctx context.Context, tx pgx.Tx, c Compra) (antecipacao.Resultado, error) {
	var ufLoja string
	var crt int
	err := tx.QueryRow(ctx, `SELECT uf, crt FROM fiscal_lojas WHERE loja_id = $1`, c.LojaID).Scan(&ufLoja, &crt)
	if err == pgx.ErrNoRows {
		return antecipacao.Resultado{Motivo: "A loja não tem dados fiscais."}, nil
	}
	if err != nil {
		return antecipacao.Resultado{}, err
	}
	if _, ok := antecipacao.Regras(ufLoja); !ok || c.Tipo != "produto" {
		return antecipacao.Resultado{UF: ufLoja, Motivo: "A UF da loja não tem antecipação parcial cadastrada."}, nil
	}
	ufOrigem, err := cadastros.UFPrincipal(ctx, tx, c.FornecedorID)
	if err != nil {
		return antecipacao.Resultado{}, err
	}
	entrada, _ := br.DataISO(c.DataEmissao)
	var xml string // compra sem XML de origem (ou sem linha) segue com texto vazio, como antes; erro de banco volta (ROB-51)
	if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT coalesce(xml_nfe_origem, '') FROM compras WHERE id = $1`, c.ID), &xml); err != nil {
		return antecipacao.Resultado{}, err
	}
	linhasXML := icmsDasLinhasDoXML(xml)
	type balde struct {
		base, destacado decimal.Decimal
		estimado        bool
	}
	baldes := map[bool]*balde{false: {}, true: {}} // chave: mercadoria importada (4%)
	for _, it := range c.Itens {
		if it.Tipo != "produto" || it.UsoConsumo {
			continue
		}
		sit, origem, err := situacaoSaidaDoItem(ctx, tx, it.ItemID, ufLoja)
		if err != nil {
			return antecipacao.Resultado{}, err
		}
		if sit != "" && antecipacao.SituacaoExcluida(ufLoja, sit) {
			continue
		}
		sub, _ := decimal.NewFromString(it.Subtotal)
		imp := origem == 1 || origem == 2 || origem == 3 || origem == 8
		b := baldes[imp]
		b.base = b.base.Add(sub)
		// ICMS destacado REAL da linha do XML (proporcional à parte da linha que esta compra cobre); sem XML, estima pela alíquota padrão.
		if l, ok := linhasXML[num.Val(it.NItemXML)]; ok && it.NItemXML != nil && l.vProd.IsPositive() {
			parte := sub.Div(l.vProd)
			if parte.GreaterThan(decimal.NewFromInt(1)) {
				parte = decimal.NewFromInt(1)
			}
			b.destacado = b.destacado.Add(l.vICMS.Mul(parte))
		} else {
			o := 0
			if imp {
				o = 1
			}
			b.destacado = b.destacado.Add(sub.Mul(antecipacao.InterestadualPadrao(ufOrigem, ufLoja, o)).Div(decimal.NewFromInt(100)))
			b.estimado = true
		}
	}
	var total antecipacao.Resultado
	for _, imp := range []bool{false, true} {
		b := baldes[imp]
		if !b.base.IsPositive() {
			continue
		}
		o := 0
		if imp {
			o = 1
		}
		dest := b.destacado.Round(2)
		r := antecipacao.Calcular(antecipacao.Entrada{UFLoja: ufLoja, UFOrigem: ufOrigem, Base: b.base, OrigemMercadoria: o, SimplesLoja: crt == 1, Entrada: entrada, ICMSDestacado: &dest, Estimado: b.estimado})
		if total.UF == "" {
			total = r
			continue
		}
		total.Base, total.ICMSDestacado = total.Base.Add(r.Base), total.ICMSDestacado.Add(r.ICMSDestacado)
		total.Apurado, total.Devido = total.Apurado.Add(r.Apurado), total.Devido.Add(r.Devido)
		total.Aplicavel = total.Aplicavel || r.Aplicavel
		total.Estimado = total.Estimado || r.Estimado
	}
	if total.UF == "" { // nenhuma mercadoria sujeita
		return antecipacao.Calcular(antecipacao.Entrada{UFLoja: ufLoja, UFOrigem: ufOrigem, Entrada: entrada}), nil
	}
	return total, nil
}

// sincronizarAntecipacao grava (ou apaga) a antecipação parcial da compra e refaz a conta a pagar do mês, que junta as compras
// do mês da loja. deve = a situação da compra lança financeiro: sem isso nada é devido ainda.
func sincronizarAntecipacao(ctx context.Context, tx pgx.Tx, c Compra, deve bool) error {
	var antiga *time.Time
	// sem antecipação anterior `antiga` fica nula, como antes; erro de banco volta (ROB-51)
	if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT competencia FROM antecipacoes_parciais WHERE compra_id = $1`, c.ID), &antiga); err != nil {
		return err
	}
	r := antecipacao.Resultado{}
	if deve {
		var err error
		if r, err = calcularAntecipacao(ctx, tx, c); err != nil {
			return err
		}
	}
	if deve && r.Aplicavel {
		memoria, _ := json.Marshal(r)
		ufOrigem, err := cadastros.UFPrincipal(ctx, tx, c.FornecedorID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO antecipacoes_parciais (tenant_id, loja_id, compra_id, competencia, uf_origem, base, aliquota_interna, icms_destacado, apurado, reducao_pct, devido, vencimento, codigo_receita, memoria)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			ON CONFLICT (tenant_id, compra_id) DO UPDATE SET competencia = $3, uf_origem = $4, base = $5, aliquota_interna = $6, icms_destacado = $7, apurado = $8, reducao_pct = $9, devido = $10, vencimento = $11, codigo_receita = $12, memoria = $13, updated_at = now()`,
			c.LojaID, c.ID, r.Competencia, ufOrigem, r.Base, r.AliquotaInterna, r.ICMSDestacado, r.Apurado, r.ReducaoPct, r.Devido, r.Vencimento, r.CodigoReceita, memoria); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, `DELETE FROM antecipacoes_parciais WHERE compra_id = $1`, c.ID); err != nil {
		return err
	}
	meses := map[time.Time]bool{}
	if antiga != nil {
		meses[antecipacao.Competencia(*antiga)] = true
	}
	if deve && r.Aplicavel {
		meses[r.Competencia] = true
	}
	for _, mes := range slices.SortedFunc(maps.Keys(meses), time.Time.Compare) { // ordem fixa: do mês mais antigo ao mais novo (ROB-79)
		if err := refazerContaAntecipacao(ctx, tx, br.Hoje(), c.LojaID, mes, c.CentroCustoID); err != nil {
			return err
		}
	}
	return nil
}

func idAjusteAntecipacao(loja uuid.UUID, competencia time.Time, k int) uuid.UUID {
	return uuid.NewSHA1(espacoAntecipacao, []byte(fmt.Sprintf("%s|%s|ajuste|%d", loja, competencia.Format("2006-01"), k)))
}

// contaPaga diz se a origem tem conta (existe), se ela já tem baixa (pago) e quanto vale.
func contaPaga(ctx context.Context, tx pgx.Tx, origem uuid.UUID) (existe, pago bool, valor decimal.Decimal, err error) {
	err = tx.QueryRow(ctx, `SELECT count(*) > 0, coalesce(bool_or(EXISTS(SELECT 1 FROM lancamento_baixas b WHERE b.lancamento_id = l.id AND b.estornada_em IS NULL)), false), coalesce(sum(l.valor), 0)
		FROM lancamentos l WHERE l.origem = 'antecipacao_parcial' AND l.origem_id = $1 AND l.deleted_at IS NULL`, origem).Scan(&existe, &pago, &valor)
	return
}

// refazerContaAntecipacao deixa o financeiro com UMA conta a pagar «ICMS antecipação parcial MM/AAAA» por loja e mês, com a soma das compras.
//   - Loja do Simples (ME/EPP): a conta mostra o valor COM a redução de 20% só até o vencimento («se pago até o vencimento»); a descrição traz o
//     valor integral, e uma conta refeita depois do vencimento já nasce com o valor integral (a redução exige pagar no prazo).
//   - Conta já paga nunca é editada: se uma compra muda depois, a diferença vira uma conta de ajuste separada (origem própria por mês e número do
//     ajuste); diferença negativa não gera crédito (fica no histórico para a apuração do contador).
func refazerContaAntecipacao(ctx context.Context, tx pgx.Tx, hoje string, loja uuid.UUID, mes time.Time, centro *uuid.UUID) error {
	var devido, cheio decimal.Decimal
	var venc time.Time
	var codigo string
	var n, estimadas int
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(devido), 0), coalesce(sum(apurado), 0), coalesce(min(vencimento), $3::date), coalesce(min(codigo_receita), ''), count(*), count(*) FILTER (WHERE memoria->>'estimado' = 'true')
		FROM antecipacoes_parciais WHERE loja_id = $1 AND competencia = $2`, loja, mes, mes).Scan(&devido, &cheio, &venc, &codigo, &n, &estimadas); err != nil {
		return err
	}
	vencido := hoje > venc.Format("2006-01-02")
	valor := devido
	if vencido {
		valor = cheio
	}
	rotulo := fmt.Sprintf("ICMS antecipação parcial %s", mes.Format("01/2006"))
	if codigo != "" {
		rotulo += " (DAE " + codigo + ")"
	}
	if !cheio.Equal(devido) {
		if vencido {
			rotulo += fmt.Sprintf(" — valor integral %s (a redução de ME/EPP só vale se paga até o vencimento)", br.Reais(cheio))
		} else {
			rotulo += fmt.Sprintf(" — %s com a redução de ME/EPP se pago até %s; valor integral %s", br.Reais(devido), br.DataBRDe(venc), br.Reais(cheio))
		}
	}
	if estimadas > 0 {
		rotulo += " — ICMS destacado estimado (sem o XML da compra)"
	}
	sincroniza := func(id uuid.UUID, rot string, v decimal.Decimal, deve bool) error {
		o := financeiro.Origem{Tipo: financeiro.Pagar, Origem: "antecipacao_parcial", ID: id, LojaID: loja, Rotulo: rot, Data: mes, CentroCustoID: centro}
		o.Parcelas = []financeiro.ParcelaOrigem{{Vencimento: venc, Valor: v, Modalidade: "boleto"}}
		_, err := financeiro.SincronizarOrigem(ctx, tx, o, deve)
		return err
	}
	deve := n > 0 && valor.IsPositive()
	idBase := idContaAntecipacao(loja, mes)
	existe, pago, valorBase, err := contaPaga(ctx, tx, idBase)
	if err != nil {
		return err
	}
	if !existe || !pago {
		if err := sincroniza(idBase, rotulo, valor, deve); err != nil {
			return err
		}
		for k := 1; ; k++ { // ajustes antigos ainda em aberto não fazem sentido com a conta principal aberta
			ex, pg, _, err := contaPaga(ctx, tx, idAjusteAntecipacao(loja, mes, k))
			if err != nil {
				return err
			}
			if !ex {
				break
			}
			if !pg {
				if err := sincroniza(idAjusteAntecipacao(loja, mes, k), rotulo, decimal.Zero, false); err != nil {
					return err
				}
			}
		}
	} else {
		pagoTotal := valorBase
		k := 1
		for ; ; k++ {
			ex, pg, v, err := contaPaga(ctx, tx, idAjusteAntecipacao(loja, mes, k))
			if err != nil {
				return err
			}
			if !ex || !pg {
				break
			}
			pagoTotal = pagoTotal.Add(v)
		}
		dif := valor.Sub(pagoTotal)
		if err := sincroniza(idAjusteAntecipacao(loja, mes, k), fmt.Sprintf("%s — ajuste %d (diferença sobre o que já foi pago)", rotulo, k), dif, dif.IsPositive()); err != nil {
			return err
		}
	}
	return audit.Log(ctx, tx, "antecipacao_parcial", idBase, "recalculada", map[string]any{"competencia": mes.Format("2006-01"), "compras": n, "total": valor.String(), "cheio": cheio.String(), "paga": pago})
}

// antecipacaoDaCompra lê a antecipação gravada (nil = não há) e a soma do mês.
func antecipacaoDaCompra(ctx context.Context, tx pgx.Tx, c Compra) (*AntecipacaoCompra, error) {
	var memoria []byte
	var comp, venc time.Time
	var ufo, codigo string
	var base, aliq, dest, apur, red, dev, totalMes decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT a.competencia, a.vencimento, a.uf_origem, a.codigo_receita, a.base, a.aliquota_interna, a.icms_destacado, a.apurado, a.reducao_pct, a.devido, a.memoria,
			(SELECT sum(devido) FROM antecipacoes_parciais m WHERE m.loja_id = a.loja_id AND m.competencia = a.competencia)
		FROM antecipacoes_parciais a WHERE a.compra_id = $1`, c.ID).Scan(&comp, &venc, &ufo, &codigo, &base, &aliq, &dest, &apur, &red, &dev, &memoria, &totalMes)
	if err == pgx.ErrNoRows {
		// Sem linha: explica o motivo quando a compra já lança financeiro (nada devido, UF sem regra, mesma UF...).
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r antecipacao.Resultado
	if err := db.DecodificarJSON(memoria, &r, "antecipacoes_parciais.memoria"); err != nil {
		return nil, err
	}
	return &AntecipacaoCompra{Aplicavel: true, UFOrigem: ufo, Base: s2(base), AliquotaInterna: aliq.StringFixed(2), ICMSDestacado: s2(dest), Apurado: s2(apur), ReducaoPct: red.StringFixed(2),
		Devido: s2(dev), Estimado: r.Estimado, Competencia: comp.Format("2006-01"), Vencimento: venc.Format("2006-01-02"), CodigoReceita: codigo, TotalDoMes: s2(totalMes), BaseLegal: r.BaseLegal}, nil
}

const intervaloAntecipacaoVencida = 6 * time.Hour

// IniciarAntecipacaoVencida liga a rotina que tira a redução de 20% (ME/EPP) das contas de antecipação parcial que passaram do
// vencimento sem baixa: a primeira rodada sai pouco depois da subida e as seguintes, a cada 6 horas.
func (s *Service) IniciarAntecipacaoVencida(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "antecipação parcial: conta vencida", Monitor: observ.MonitorIntervalo("antecipacao-vencida", intervaloAntecipacaoVencida, 30, 60), AtrasoInicial: time.Minute, Intervalo: intervaloAntecipacaoVencida}, func(ctx context.Context) error {
		_, err := s.RenovarAntecipacoesVencidas(ctx, br.Hoje())
		return err
	})
}

// RenovarAntecipacoesVencidas refaz, empresa por empresa (sob RLS), as contas «ICMS antecipação parcial» de ME/EPP cujo vencimento
// já passou em «hoje» (AAAA-MM-DD) e que ainda não têm baixa: o valor volta ao integral, porque a redução exige pagar no prazo.
// Conta com baixa nunca é tocada. Devolve quantas contas foram refeitas.
func (s *Service) RenovarAntecipacoesVencidas(ctx context.Context, hoje string) (int, error) {
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id, loja_id, competencia FROM antecipacoes_parciais WHERE devido <> apurado AND vencimento < $1::date`, hoje)
	if err != nil {
		return 0, err
	}
	type mesLoja struct {
		tenant, loja uuid.UUID
		mes          time.Time
	}
	var alvos []mesLoja
	for rows.Next() {
		var a mesLoja
		if err := rows.Scan(&a.tenant, &a.loja, &a.mes); err != nil {
			rows.Close()
			return 0, err
		}
		alvos = append(alvos, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	var primeiro error
	for _, a := range alvos {
		c := authctx.With(ctx, authctx.Principal{TenantID: a.tenant, Nome: "Antecipação parcial (vencimento)", Tipo: "sistema", Canal: "agendador", TodasLojas: true})
		feita := false
		err := s.db.Tx(c, func(tx pgx.Tx) error {
			existe, pago, _, err := contaPaga(c, tx, idContaAntecipacao(a.loja, a.mes))
			if err != nil || !existe || pago {
				return err
			}
			var centro *uuid.UUID // sem lançamento (ou sem centro de custo) fica nulo, como antes; erro de banco volta (ROB-51)
			if _, err := db.Opcional(tx.QueryRow(c, `SELECT centro_custo_id FROM lancamentos WHERE origem = 'antecipacao_parcial' AND origem_id = $1 AND deleted_at IS NULL LIMIT 1`, idContaAntecipacao(a.loja, a.mes)), &centro); err != nil {
				return err
			}
			feita = true
			return refazerContaAntecipacao(c, tx, hoje, a.loja, a.mes, centro)
		})
		if err != nil {
			slog.ErrorContext(ctx, "antecipação parcial: refazer conta vencida", "tenant", a.tenant, "err", err)
			if primeiro == nil {
				primeiro = err
			}
			continue
		}
		if feita {
			n++
		}
	}
	return n, primeiro
}
