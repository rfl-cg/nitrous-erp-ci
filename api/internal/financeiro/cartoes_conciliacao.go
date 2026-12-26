package financeiro

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/num"
)

// Casamento do repasse (depósito da adquirente) com a linha do extrato do banco e baixa das contas a receber (CON-01).
//
// Quando a linha é conciliada, cada conta a receber das parcelas pagas naquele repasse é baixada pelo valor bruto, com a taxa da
// adquirente na própria baixa como «tarifa» (despesa, na conta do plano escolhida na configuração; o dinheiro que entra na conta
// é o líquido). A linha vira uma linha agrupada (OE-14): desfazer a conciliação estorna todas as baixas e solta o repasse.

const (
	propostaCartao = "cartao"
	regraCartao    = "cartao"
)

type pagamentoCartao struct {
	ID         uuid.UUID
	Loja       uuid.UUID
	Adquirente string
	Chave      string
	Data       time.Time
	Valor      decimal.Decimal
	Carteira   string
	LinhaID    *uuid.UUID
}

const pagamentoCols = `p.id, p.loja_id, p.adquirente, p.chave, p.data, p.valor, p.carteira, p.extrato_linha_id`

func lerPagamentoCartao(r pgx.CollectableRow) (pagamentoCartao, error) {
	var p pagamentoCartao
	return p, r.Scan(&p.ID, &p.Loja, &p.Adquirente, &p.Chave, &p.Data, &p.Valor, &p.Carteira, &p.LinhaID)
}

func pagamentosPendentesCartao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, adq string) ([]pagamentoCartao, error) {
	rows, err := tx.Query(ctx, `SELECT `+pagamentoCols+` FROM cartao_pagamentos p WHERE p.loja_id = $1 AND p.adquirente = $2 AND p.extrato_linha_id IS NULL ORDER BY p.data, p.chave LIMIT 500`, loja, adq)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, lerPagamentoCartao)
}

// linhasDoRepasse devolve as linhas pendentes do extrato da conta que podem ser este repasse: entrada do mesmo valor (dentro da
// tolerância) numa data próxima, ainda não ligada a outro repasse. As mais próximas da data primeiro.
func linhasDoRepasse(ctx context.Context, tx pgx.Tx, contaID uuid.UUID, p pagamentoCartao, cfg cfgCartao) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT x.id FROM extrato_linhas x
		WHERE x.conta_id = $1 AND x.situacao = 'pendente' AND x.valor > 0 AND abs(x.valor - $2) <= $3 AND abs(x.data - $4::date) <= $5
		  AND NOT EXISTS (SELECT 1 FROM cartao_pagamentos c WHERE c.extrato_linha_id = x.id)
		ORDER BY abs(x.data - $4::date), abs(x.valor - $2), x.id LIMIT 20`, contaID, p.Valor, cfg.TolValor, p.Data, cfg.TolDias)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

type parcelaRepasse struct {
	ID        uuid.UUID
	Lanc      *uuid.UUID
	Numero    int
	NSU       string
	Bruto     decimal.Decimal
	Liquido   decimal.Decimal
	Transacao uuid.UUID
}

type repasse struct {
	Pg       pagamentoCartao
	Parcelas []parcelaRepasse
	Soma     decimal.Decimal // líquido das parcelas
	Ajustes  decimal.Decimal // cancelamentos e chargebacks descontados neste dia
}

func (r repasse) taxaTotal() decimal.Decimal {
	t := decimal.Zero
	for _, p := range r.Parcelas {
		t = t.Add(p.Bruto.Sub(p.Liquido))
	}
	return t
}

// calcularRepasse acha as parcelas que fecham com o valor do depósito. Primeiro pela chave do pagamento (PaymentKey/PaymentId do
// arquivo); se não fechar, pelas parcelas pagas no mesmo dia. Nunca baixa nada.
func calcularRepasse(ctx context.Context, tx pgx.Tx, pg pagamentoCartao, cfg cfgCartao, travar bool) (repasse, error) {
	out := repasse{Pg: pg}
	lock := ""
	if travar {
		lock = " FOR UPDATE OF p"
	}
	base := `SELECT p.id, p.lancamento_id, p.numero, t.chave, p.valor_bruto, p.valor_liquido, t.id
		FROM cartao_parcelas p JOIN cartao_transacoes t ON t.id = p.transacao_id
		WHERE t.loja_id = $1 AND t.adquirente = $2 AND p.situacao = 'paga' AND p.baixa_id IS NULL AND `
	buscar := func(cond string, args ...any) ([]parcelaRepasse, decimal.Decimal, error) {
		rows, err := tx.Query(ctx, base+cond+` ORDER BY t.chave, p.numero`+lock, append([]any{pg.Loja, pg.Adquirente}, args...)...)
		if err != nil {
			return nil, decimal.Zero, err
		}
		ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (parcelaRepasse, error) {
			var x parcelaRepasse
			return x, r.Scan(&x.ID, &x.Lanc, &x.Numero, &x.NSU, &x.Bruto, &x.Liquido, &x.Transacao)
		})
		soma := decimal.Zero
		for _, p := range ps {
			soma = soma.Add(p.Liquido)
		}
		return ps, soma, err
	}
	var ajustes decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(CASE WHEN e.tipo = 'cancelamento' THEN e.cobrado ELSE e.valor END), 0)
		FROM cartao_eventos e JOIN cartao_transacoes t ON t.id = e.transacao_id
		WHERE t.loja_id = $1 AND t.adquirente = $2 AND e.cobranca_em = $3::date AND e.tipo IN ('cancelamento', 'chargeback')`, pg.Loja, pg.Adquirente, pg.Data).Scan(&ajustes); err != nil {
		return out, err
	}
	fecha := func(soma decimal.Decimal) bool { return abs(soma.Sub(pg.Valor)).LessThanOrEqual(cfg.TolValor) }
	var ps []parcelaRepasse
	var soma decimal.Decimal
	var err error
	if pg.Chave != "" {
		if ps, soma, err = buscar(`p.pagamento_chave = $3`, pg.Chave); err != nil {
			return out, err
		}
	}
	if len(ps) == 0 || !fecha(soma) && !fecha(soma.Sub(ajustes)) {
		if ps, soma, err = buscar(`p.pago_em = $3::date`, pg.Data); err != nil {
			return out, err
		}
	}
	out.Parcelas, out.Soma = ps, soma
	switch {
	case len(ps) == 0:
		return out, apperr.Conflict("Nenhuma parcela paga da adquirente confere com este repasse.")
	case fecha(soma):
	case ajustes.IsPositive() && fecha(soma.Sub(ajustes)):
		out.Ajustes = ajustes
		return out, apperr.Conflict(fmt.Sprintf("Este repasse tem cancelamento ou chargeback descontado (%s): concilie a linha do banco manualmente.", br.Reais(ajustes)))
	default:
		return out, apperr.Conflict(fmt.Sprintf("As parcelas pagas somam %s e o repasse é %s: o arquivo está incompleto ou há parcelas de outro repasse no mesmo dia.", br.Reais(soma), br.Reais(pg.Valor)))
	}
	var sem []string
	for _, p := range ps {
		if p.Lanc == nil {
			sem = append(sem, p.NSU)
		}
	}
	if len(sem) > 0 {
		return out, apperr.Conflict(avisoParcelasSemConta(sem))
	}
	return out, nil
}

// avisoParcelasSemConta é o bloqueio do repasse com parcelas sem conta a receber: a contagem é de todas elas, mas só os três
// primeiros NSU vão no texto.
func avisoParcelasSemConta(nsus []string) string {
	n := len(nsus)
	if n > 3 {
		nsus = append(nsus[:3:3], "…")
	}
	return fmt.Sprintf("%s deste repasse ainda não %s conta a receber (NSU %s): vincule antes de conciliar.", texto.Plural(n, "parcela", "parcelas"), texto.Forma(n, "tem", "têm"), strings.Join(nsus, ", "))
}

// conciliarPagamentoTx concilia a linha (já travada) com o repasse: baixa cada conta a receber pelo bruto com a taxa como tarifa e
// liga os itens à linha. Tudo ou nada: qualquer recusa desfaz a transação de quem chama.
func (s *Service) conciliarPagamentoTx(ctx context.Context, tx pgx.Tx, extratoID uuid.UUID, l linhaTravada, pagID uuid.UUID, confirmarMaquininha bool) error {
	if err := exigir(ctx, Receber, "baixar"); err != nil {
		return err
	}
	if err := jaResolvida(l); err != nil {
		return err
	}
	if !l.valor.IsPositive() {
		return apperr.Invalid(map[string]string{"linha_id": "Um repasse é uma entrada: escolha uma linha de crédito."})
	}
	rows, err := tx.Query(ctx, `SELECT `+pagamentoCols+` FROM cartao_pagamentos p WHERE p.id = $1 FOR UPDATE`, pagID)
	if err != nil {
		return err
	}
	pgs, err := pgx.CollectRows(rows, lerPagamentoCartao)
	if err != nil {
		return err
	}
	if len(pgs) == 0 {
		return apperr.NotFound("Repasse")
	}
	pg := pgs[0]
	if pg.LinhaID != nil {
		return apperr.Conflict("Este repasse já foi conciliado com uma linha do extrato.")
	}
	var lojaExtrato uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM extratos WHERE id = $1`, extratoID).Scan(&lojaExtrato); err != nil {
		return err
	}
	if lojaExtrato != pg.Loja {
		return apperr.Conflict("O extrato é de uma loja diferente da do repasse.")
	}
	cfg, err := lerCfg(ctx, tx, pg.Adquirente, pg.Loja)
	if err != nil {
		return err
	}
	if abs(l.valor.Sub(pg.Valor)).GreaterThan(cfg.TolValor) {
		return apperr.Invalid(map[string]string{"linha_id": fmt.Sprintf("A linha do banco (%s) não confere com o repasse (%s).", br.Reais(l.valor), br.Reais(pg.Valor))})
	}
	rep, err := calcularRepasse(ctx, tx, pg, cfg, true)
	if err != nil {
		return err
	}
	// trava as contas a receber em ordem de id (sem travas em círculo entre conciliações simultâneas)
	ordem := make([]int, len(rep.Parcelas))
	for i := range ordem {
		ordem[i] = i
	}
	sort.Slice(ordem, func(a, b int) bool {
		return rep.Parcelas[ordem[a]].Lanc.String() < rep.Parcelas[ordem[b]].Lanc.String()
	})
	type parte struct {
		p      parcelaRepasse
		x      linha
		valor  decimal.Decimal
		tarifa decimal.Decimal
	}
	partes := make([]parte, len(rep.Parcelas))
	for _, i := range ordem {
		p := rep.Parcelas[i]
		x, err := carregar(ctx, tx, "", *p.Lanc, true)
		if err != nil {
			return err
		}
		switch {
		case x.Tipo != Receber || x.CanceladoEm != nil:
			return apperr.Conflict(fmt.Sprintf("A conta %d não é uma conta a receber ativa.", x.Numero))
		case x.saldo().Sign() <= 0:
			return apperr.Conflict(fmt.Sprintf("A conta a receber %d já está quitada (NSU %s).", x.Numero, p.NSU))
		case abs(x.saldo().Sub(p.Bruto)).GreaterThan(cfg.TolValor):
			return apperr.Conflict(fmt.Sprintf("A conta a receber %d tem saldo de %s e a parcela da adquirente é de %s (NSU %s): ajuste a conta ou desvincule a parcela.", x.Numero, br.Reais(x.saldo()), br.Reais(p.Bruto), p.NSU))
		}
		// a cobrança na maquininha que gerou esta venda é o próprio dinheiro do repasse; qualquer outra pede confirmação
		if err := confirmarBaixaNaMaquininha(ctx, tx, x.ID, confirmarMaquininha, p.Transacao); err != nil {
			return err
		}
		partes[i] = parte{p: p, x: x, valor: x.saldo(), tarifa: p.Bruto.Sub(p.Liquido)}
		if partes[i].tarifa.IsNegative() {
			partes[i].tarifa = decimal.Zero
		}
	}
	// o dinheiro que entra é o líquido: se a soma não fechar nos centavos com a linha, a diferença vai para a tarifa do maior item
	efeito := decimal.Zero
	maior := 0
	for i, p := range partes {
		efeito = efeito.Add(p.valor.Sub(p.tarifa))
		if p.valor.GreaterThan(partes[maior].valor) {
			maior = i
		}
	}
	if dif := efeito.Sub(l.valor); !dif.IsZero() {
		if dif.Abs().GreaterThan(cfg.TolValor) { // o total absorvido na taxa nunca passa da tolerância
			return apperr.Conflict(fmt.Sprintf("As contas a receber somam %s líquidos e a linha do banco é de %s (diferença de %s, acima da tolerância de %s): concilie manualmente.", br.Reais(efeito), br.Reais(l.valor), br.Reais(dif.Abs()), br.Reais(cfg.TolValor)))
		}
		t := partes[maior].tarifa.Add(dif)
		if t.IsNegative() || t.GreaterThanOrEqual(partes[maior].valor) {
			return apperr.Conflict("A diferença entre as parcelas e a linha do banco não é explicada pela taxa:  concilie manualmente.")
		}
		partes[maior].tarifa = t
	}
	conta := l.contaID
	obs := "Conciliação de cartões (" + pg.Adquirente + ")"
	type feito struct {
		lanc, baixa uuid.UUID
		efeito      decimal.Decimal
	}
	var feitos []feito
	for i := range partes {
		p := partes[i]
		vb := valoresBaixa{data: l.data, valor: p.valor, tarifa: p.tarifa, conta: &conta, obs: obs + " NSU " + p.p.NSU}
		if p.tarifa.IsPositive() && cfg.PlanoID != nil {
			vb.tarPlano = cfg.PlanoID
		}
		if _, err := registrarBaixa(ctx, tx, p.x, vb); err != nil {
			return err
		}
		baixa, err := baixaAtiva(ctx, tx, p.x.ID)
		if err != nil {
			return err
		}
		ef := p.valor.Sub(p.tarifa)
		if !ef.IsPositive() {
			return apperr.Conflict("A taxa da parcela é maior que o valor: confira o arquivo da adquirente.")
		}
		feitos = append(feitos, feito{p.x.ID, baixa, ef})
		if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET baixa_id = $2, updated_at = now() WHERE id = $1`, p.p.ID, baixa); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lancamento", p.x.ID, "conciliado", map[string]any{"extrato": extratoID, "linha": l.ID, "cartao": pg.Adquirente, "tarifa": num.S2(p.tarifa)}); err != nil {
			return err
		}
	}
	for i, ft := range feitos {
		if _, err := tx.Exec(ctx, `INSERT INTO extrato_linha_itens (id, tenant_id, linha_id, lancamento_id, baixa_id, valor, ordem) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
			uuid.Must(uuid.NewV7()), l.ID, ft.lanc, ft.baixa, ft.efeito, i); err != nil {
			return err
		}
	}
	if err := marcarConciliada(ctx, tx, l, feitos[0].lanc, &feitos[0].baixa, true, false, regraCartao, nil); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE extrato_linhas SET agrupada = true WHERE id = $1`, l.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE cartao_pagamentos SET extrato_linha_id = $2, conciliado_em = now(), conciliado_por = $3 WHERE id = $1`, pg.ID, l.ID, authctx.Atual(ctx).Nome); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "extrato", extratoID, "repasse_cartao", map[string]any{"linha": l.ID, "repasse": pg.ID, "parcelas": len(feitos), "taxa": num.S2(rep.taxaTotal()), "valor": num.S2(l.valor)})
}

// soltarCartoesDaLinha desfaz o que a conciliação de cartões ligou na linha (chamado por desfazerLinhaTx): as parcelas voltam a ficar
// sem baixa e o repasse volta para a fila.
func soltarCartoesDaLinha(ctx context.Context, tx pgx.Tx, linhaID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE cartao_parcelas SET baixa_id = NULL, updated_at = now() WHERE baixa_id IN (SELECT baixa_id FROM extrato_linha_itens WHERE linha_id = $1)`, linhaID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE cartao_pagamentos SET extrato_linha_id = NULL, conciliado_em = NULL, conciliado_por = '' WHERE extrato_linha_id = $1`, linhaID)
	return err
}

// propostasCartao propõe, para as linhas de entrada que sobraram das regras salvas, o repasse da adquirente que casa em valor e data
// (dentro da tolerância da configuração) e que de fato pode ser conciliado agora (as parcelas fecham e têm conta a receber). Cada
// repasse é proposto para uma linha só. Devolve as linhas que continuam sem proposta.
func propostasCartao(ctx context.Context, tx pgx.Tx, contaID uuid.UUID, linhas []*ExtratoLinhaBancaria) ([]*ExtratoLinhaBancaria, error) {
	var entradas int
	for _, l := range linhas {
		if l.valor.IsPositive() {
			entradas++
		}
	}
	if entradas == 0 {
		return linhas, nil
	}
	rows, err := tx.Query(ctx, `SELECT `+pagamentoCols+` FROM cartao_pagamentos p
		JOIN cartao_config c ON c.tenant_id = p.tenant_id AND c.loja_id = p.loja_id AND c.adquirente = p.adquirente
		WHERE c.conta_bancaria_id = $1 AND p.extrato_linha_id IS NULL ORDER BY p.data, p.chave LIMIT 500`, contaID)
	if err != nil {
		return nil, err
	}
	pgs, err := pgx.CollectRows(rows, lerPagamentoCartao)
	if err != nil || len(pgs) == 0 {
		return linhas, err
	}
	cfgs := map[string]cfgCartao{}
	usados := map[uuid.UUID]bool{}
	pronto := map[uuid.UUID]bool{}
	var restantes []*ExtratoLinhaBancaria
	for _, l := range linhas {
		if !l.valor.IsPositive() || l.Proposta != nil {
			restantes = append(restantes, l)
			continue
		}
		var achados []pagamentoCartao
		for _, p := range pgs {
			if usados[p.ID] {
				continue
			}
			ck := p.Adquirente + p.Loja.String()
			cfg, ok := cfgs[ck]
			if !ok {
				if cfg, err = lerCfg(ctx, tx, p.Adquirente, p.Loja); err != nil {
					return nil, err
				}
				cfgs[ck] = cfg
			}
			dias := int(l.data.Sub(p.Data).Hours() / 24)
			if dias < 0 {
				dias = -dias
			}
			if abs(l.valor.Sub(p.Valor)).LessThanOrEqual(cfg.TolValor) && dias <= cfg.TolDias {
				achados = append(achados, p)
			}
		}
		var escolhido *pagamentoCartao
		for i := range achados {
			p := achados[i]
			bom, visto := pronto[p.ID]
			if !visto {
				_, e := calcularRepasse(ctx, tx, p, cfgs[p.Adquirente+p.Loja.String()], false)
				bom = e == nil
				pronto[p.ID] = bom
			}
			if bom && escolhido == nil {
				escolhido = &achados[i]
			}
		}
		if escolhido == nil {
			restantes = append(restantes, l)
			continue
		}
		usados[escolhido.ID] = true
		desc := fmt.Sprintf("Repasse %s de %s (%s)", texto.Capitalizar(escolhido.Adquirente), br.DataBRDe(escolhido.Data), escolhido.Carteira)
		l.Proposta = &PropostaConciliacao{Origem: propostaCartao, Acao: "cartao", Pontos: 97, RegraNome: "Repasse da adquirente", unica: len(achados) == 1, cartaoID: escolhido.ID, cartaoDestino: desc}
	}
	return restantes, nil
}

// ---------- Ações pela tela ----------

type ConciliarRepasseAdquirenteInput struct {
	LinhaID uuid.UUID `json:"linha_id,omitempty" required:"false" doc:"Linha de crédito do extrato do banco que recebeu o repasse"`
	// MP-04
	ConfirmarMaquininha bool `json:"confirmar_cobranca_na_maquininha,omitempty" required:"false" doc:"Conciliar mesmo havendo cobrança de alguma conta na maquininha (sem isso, 409 cobranca-na-maquininha)"`
}

// ConciliarRepasseCartao concilia o repasse com a linha escolhida (ou, sem linha, com a única linha que casa em valor e data).
func (s *Service) ConciliarRepasseCartao(ctx context.Context, id uuid.UUID, in ConciliarRepasseAdquirenteInput) (RepasseAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return RepasseAdquirente{}, err
	}
	var out RepasseAdquirente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		pg, err := obterPagamentoCartao(ctx, tx, id)
		if err != nil {
			return err
		}
		linha := in.LinhaID
		if linha == uuid.Nil {
			cfg, err := lerCfg(ctx, tx, pg.Adquirente, pg.Loja)
			if err != nil {
				return err
			}
			if cfg.ContaID == nil {
				return apperr.Conflict("Escolha a conta bancária da adquirente na configuração para conciliar os repasses com o extrato.")
			}
			ls, err := linhasDoRepasse(ctx, tx, *cfg.ContaID, pg, cfg)
			if err != nil {
				return err
			}
			if len(ls) != 1 {
				if len(ls) == 0 {
					return apperr.Conflict("Não há linha pendente no extrato com este valor e data: importe o extrato do banco ou escolha a linha.")
				}
				return apperr.Conflict("Mais de uma linha do extrato pode ser este repasse: escolha a linha.")
			}
			linha = ls[0]
		}
		var extratoID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT extrato_id FROM extrato_linhas WHERE id = $1`, linha).Scan(&extratoID); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Linha do extrato")
			}
			return err
		}
		l, err := travarLinha(ctx, tx, extratoID, linha)
		if err != nil {
			return err
		}
		if err := s.conciliarPagamentoTx(ctx, tx, extratoID, l, id, in.ConfirmarMaquininha); err != nil {
			return err
		}
		out, err = s.repasseParaTela(ctx, tx, id)
		return err
	})
	return out, err
}

// ConciliarRepassesCartao concilia, de uma vez, todos os repasses da loja que têm uma linha única no extrato e que fecham. Cada um
// roda num savepoint: o que falha é anotado e não derruba os outros (mesma ideia do lote da conciliação).
func (s *Service) ConciliarRepassesCartao(ctx context.Context, adq string, lojaID *uuid.UUID) (LoteRepassesAdquirente, error) {
	if err := exigirCartoes(ctx); err != nil {
		return LoteRepassesAdquirente{}, err
	}
	out := LoteRepassesAdquirente{Itens: []ItemLoteRepasse{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaCartao(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		cfg, err := lerCfg(ctx, tx, adq, loja)
		if err != nil {
			return err
		}
		if cfg.ContaID == nil {
			return apperr.Conflict("Escolha a conta bancária da adquirente na configuração para conciliar os repasses com o extrato.")
		}
		pgs, err := pagamentosPendentesCartao(ctx, tx, loja, adq)
		if err != nil {
			return err
		}
		for _, p := range pgs {
			it := ItemLoteRepasse{RepasseID: p.ID, Data: p.Data.Format("2006-01-02"), Valor: num.S2(p.Valor)}
			ls, err := linhasDoRepasse(ctx, tx, *cfg.ContaID, p, cfg)
			if err != nil {
				return err
			}
			if len(ls) != 1 {
				it.Situacao, it.Motivo = "pulado", "Não há uma linha única no extrato para este repasse."
				if len(ls) == 0 {
					it.Motivo = "Nenhuma linha pendente do extrato corresponde em valor e data."
				}
				out.Itens = append(out.Itens, it)
				out.Pulados++
				continue
			}
			err = db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
				var extratoID uuid.UUID
				if err := sp.QueryRow(ctx, `SELECT extrato_id FROM extrato_linhas WHERE id = $1`, ls[0]).Scan(&extratoID); err != nil {
					return err
				}
				l, err := travarLinha(ctx, sp, extratoID, ls[0])
				if err != nil {
					return err
				}
				return s.conciliarPagamentoTx(ctx, sp, extratoID, l, p.ID, false) // o lote nunca confirma por ninguém
			})
			if db.FalhaDoSavepoint(err) {
				return err
			}
			if err != nil {
				if _, ok := apperr.As(err); !ok && ctx.Err() != nil {
					return err
				}
				it.Situacao, it.Motivo = "falha", motivoDe(semConfirmarAqui(err))
				out.Itens = append(out.Itens, it)
				out.Falhas++
				continue
			}
			it.Situacao = "conciliado"
			out.Itens = append(out.Itens, it)
			out.Conciliados++
		}
		return nil
	})
	return out, err
}

type ItemLoteRepasse struct {
	RepasseID uuid.UUID `json:"repasse_id"`
	Data      string    `json:"data"`
	Valor     string    `json:"valor"`
	Situacao  string    `json:"situacao" enum:"conciliado,pulado,falha"`
	Motivo    string    `json:"motivo"`
}

type LoteRepassesAdquirente struct {
	Conciliados int               `json:"conciliados"`
	Pulados     int               `json:"pulados"`
	Falhas      int               `json:"falhas"`
	Itens       []ItemLoteRepasse `json:"itens"`
}
