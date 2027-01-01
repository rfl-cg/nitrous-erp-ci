package financeiro

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// permRelatorios guarda a DRE e o fluxo de caixa: mostram o resultado inteiro da empresa.
const permRelatorios = "financeiro.relatorios.ver"

const maxMesesRelatorio = 36

type FiltroDRE struct {
	LojaID               string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	BuscarPor            string `query:"buscar_por" enum:"movimentacao,competencia," doc:"movimentacao (padrão) = pela data da baixa; competencia = pela data de competência do lançamento"`
	De                   string `query:"de" doc:"Mês inicial (AAAA-MM). Padrão: dois meses antes do atual"`
	Ate                  string `query:"ate" doc:"Mês final (AAAA-MM). Padrão: o mês atual"`
	Situacao             string `query:"situacao" enum:"em_aberto,em_atraso,pago," doc:"Situação do lançamento: em aberto (a vencer), em atraso ou pago. Vazio: todas"`
	CentroCustoID        string `query:"centro_custo_id"`
	CategoriaID          string `query:"categoria_id" doc:"Só uma linha (ou um grupo inteiro) da DRE"`
	ExibirTransferencias bool   `query:"exibir_transferencias" default:"true" doc:"Inclui os lançamentos de transferência entre contas"`
}

type DREMes struct {
	Chave  string `json:"chave" doc:"AAAA-MM"`
	Rotulo string `json:"rotulo" doc:"Ex.: Set/2026"`
}

type DRELinha struct {
	ID        *uuid.UUID `json:"id" doc:"Categoria da DRE. Vazio na linha que reúne as contas vinculadas diretamente ao grupo"`
	GrupoID   *uuid.UUID `json:"grupo_id" doc:"Grupo a que a linha pertence; vazio: linha principal"`
	Nivel     int        `json:"nivel" enum:"1,2" doc:"1 = linha principal (grupo ou totalizador), 2 = linha dentro de um grupo"`
	Nome      string     `json:"nome"`
	Tipo      string     `json:"tipo" enum:"receita,despesa,totalizador"`
	Padrao    string     `json:"padrao" doc:"Categoria em que o sistema lança automaticamente (juros, multas, descontos e tarifas das baixas, custo dos produtos)"`
	Sintetica bool       `json:"sintetica" doc:"Linha criada apenas para exibir as contas vinculadas diretamente ao grupo"`
	Valores   []string   `json:"valores" doc:"Um valor por mês de 'meses': receita positiva, despesa negativa, totalizador acumulado"`
	Total     string     `json:"total"`
}

type DRE struct {
	De                   string     `json:"de" doc:"Primeiro dia do mês inicial"`
	Ate                  string     `json:"ate" doc:"Último dia do mês final"`
	BuscarPor            string     `json:"buscar_por" enum:"movimentacao,competencia"`
	ExibirTransferencias bool       `json:"exibir_transferencias"`
	Meses                []DREMes   `json:"meses"`
	Linhas               []DRELinha `json:"linhas" doc:"Na ordem da DRE: cada grupo seguido das suas linhas; os totalizadores acumulam os grupos acima"`
	Resultado            string     `json:"resultado" doc:"Lucro ou prejuízo do período: soma de todos os grupos de receita e despesa"`
	ForaDRE              []string   `json:"fora_dre" doc:"Por mês: lançamentos de contas que não estão em nenhuma categoria ativa. Resultado + fora da DRE = movimento total dos lançamentos"`
	ForaDRETotal         string     `json:"fora_dre_total"`
}

var mesesAbrev = [...]string{"Jan", "Fev", "Mar", "Abr", "Mai", "Jun", "Jul", "Ago", "Set", "Out", "Nov", "Dez"}

func rotuloMes(t time.Time) string { return fmt.Sprintf("%s/%d", mesesAbrev[t.Month()-1], t.Year()) }

// lerMes aceita AAAA-MM ou uma data AAAA-MM-DD e devolve o primeiro dia do mês.
func lerMes(f apperr.Fields, campo, s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range []string{"2006-01", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			p := br.InicioMesEm(t, time.UTC)
			return &p
		}
	}
	f.Add(campo, "Use o formato AAAA-MM.")
	return nil
}

func mesesEntre(ini, fim time.Time) []time.Time {
	var out []time.Time
	for m := br.InicioMesEm(ini, time.UTC); !m.After(fim); m = m.AddDate(0, 1, 0) {
		out = append(out, m)
	}
	return out
}

func indiceMes(ini, d time.Time) int {
	return (d.Year()-ini.Year())*12 + int(d.Month()) - int(ini.Month())
}

// fatoDRE é uma origem de valores da DRE (um lançamento ou uma baixa) já com as linhas do rateio.
type fatoDRE struct {
	id                             uuid.UUID // lançamento (competência), baixa (caixa) ou item de fatura do cartão de origem
	origem                         string    // o que o id é: origemDRELancamento, origemDREBaixa ou origemDRECartao
	tipo                           string
	data                           time.Time
	total, juros, desconto, tarifa decimal.Decimal
	linhas                         []linhaFato
	// YT-02: conta do plano e centro próprios de juros (e multa), desconto e tarifa da baixa; nil = categoria padrão, rateada como o lançamento
	jurosPlano, jurosCentro, descPlano, descCentro, tarPlano, tarCentro *uuid.UUID
}

type linhaFato struct {
	plano  uuid.UUID
	centro *uuid.UUID
	pct    decimal.Decimal
}

// pesos devolve os percentuais das linhas (o lançamento sem rateio tem uma linha só).
func (f fatoDRE) pesos() []decimal.Decimal {
	p := make([]decimal.Decimal, len(f.linhas))
	for i, l := range f.linhas {
		p[i] = l.pct
	}
	return p
}

// parcelaDRE é um pedaço de um fato que entrou numa célula da DRE: é o que a lista por trás da célula mostra.
type parcelaDRE struct {
	cat        uuid.UUID // categoria que recebeu; Nil = fora da DRE
	mes        int
	origem     string
	id         uuid.UUID
	componente string // valor, juros, desconto ou tarifa
	plano      uuid.UUID
	v          decimal.Decimal
}

type catDRE struct {
	id, parent uuid.UUID
	temPai     bool
	nome, tipo string
	padrao     string
	ativo      bool
	ordem      int
}

// DRE monta a DRE gerencial: uma coluna por mês, os grupos e linhas das categorias da DRE (com as contas do plano
// de contas ligadas a elas) e os totalizadores. Receita entra com sinal positivo e despesa com negativo.
//
// Pela data de movimentação, entram as baixas do período: o valor baixado vai para a categoria da conta do plano
// (rateado, se houver rateio) e juros, multa, desconto e tarifa da baixa vão para as categorias "padrão". Pela
// competência, entra o total de cada lançamento (valor + juros - desconto) no mês de competência, e as baixas
// do período só acrescentam o que é próprio delas (juros, multa, desconto e tarifa).
func (s *Service) DRE(ctx context.Context, fl FiltroDRE) (DRE, error) {
	return s.dre(ctx, fl, nil)
}

// dre é a conta da DRE. Com `detalhar`, ela também guarda cada parcela somada e as entrega, na mesma transação, para a
// lista por trás de uma célula (os mesmos fatos e a mesma conta, então a soma é sempre a da célula).
func (s *Service) dre(ctx context.Context, fl FiltroDRE, detalhar func(tx pgx.Tx, d DRE, parcelas []parcelaDRE) error) (DRE, error) {
	if err := perms.Require(ctx, permRelatorios); err != nil {
		return DRE{}, err
	}
	f := apperr.Fields{}
	h := br.HojeData()
	ini, fim := br.InicioMesEm(h, time.UTC).AddDate(0, -2, 0), br.InicioMesEm(h, time.UTC)
	if d := lerMes(f, "de", fl.De); d != nil {
		ini = *d
	}
	if d := lerMes(f, "ate", fl.Ate); d != nil {
		fim = *d
	}
	porCompetencia := false
	switch fl.BuscarPor {
	case "", "movimentacao":
	case "competencia":
		porCompetencia = true
	default:
		f.Add("buscar_por", "Use movimentacao ou competencia.")
	}
	db.OpcaoFiltro(f, "situacao", fl.Situacao, "em_aberto", "em_atraso", "pago")
	if fim.Before(ini) {
		f.Add("ate", "O mês final não pode ser antes do inicial.")
	} else if len(mesesEntre(ini, fim)) > maxMesesRelatorio {
		f.Add("ate", fmt.Sprintf("Escolha um período de até %d meses.", maxMesesRelatorio))
	}
	var centro, categoria *uuid.UUID
	for _, x := range []struct {
		campo, v string
		dest     **uuid.UUID
	}{{"centro_custo_id", fl.CentroCustoID, &centro}, {"categoria_id", fl.CategoriaID, &categoria}} {
		if strings.TrimSpace(x.v) == "" {
			continue
		}
		if id, err := uuid.Parse(x.v); err != nil {
			f.Add(x.campo, "Identificador inválido.")
		} else {
			*x.dest = &id
		}
	}
	if err := f.Err(); err != nil {
		return DRE{}, err
	}
	fimDia := br.FimMes(fim)
	meses := mesesEntre(ini, fim)
	out := DRE{De: ini.Format("2006-01-02"), Ate: fimDia.Format("2006-01-02"), BuscarPor: "movimentacao", ExibirTransferencias: fl.ExibirTransferencias,
		Meses: make([]DREMes, len(meses)), Linhas: []DRELinha{}}
	if porCompetencia {
		out.BuscarPor = "competencia"
	}
	for i, m := range meses {
		out.Meses[i] = DREMes{Chave: m.Format("2006-01"), Rotulo: rotuloMes(m)}
	}

	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cats, err := carregarCategorias(ctx, tx)
		if err != nil {
			return err
		}
		planoCat, err := carregarPlanoCategoria(ctx, tx)
		if err != nil {
			return err
		}
		// condições comuns aos lançamentos
		c := db.NovasCondicoes("l.deleted_at IS NULL", "l.cancelado_em IS NULL")
		if lojas, filtrar, err := perms.FiltroLojas(ctx, tx, fl.LojaID); err != nil {
			return err
		} else if filtrar {
			c.Add("l.loja_id = ANY(?)", lojas)
		}
		switch fl.Situacao {
		case "pago":
			c.Raw("s.quitado")
		case "em_aberto":
			c.Raw("NOT s.quitado AND l.vencimento >= " + hojeSQL())
		case "em_atraso":
			c.Raw("NOT s.quitado AND l.vencimento < " + hojeSQL())
		}
		c.Raw("l.origem <> 'adiantamento'") // FIN-10: pagamento antecipado é crédito do fornecedor, não despesa; a despesa é a conta que ele abate
		if !fl.ExibirTransferencias {
			c.Raw("l.origem <> 'transferencia'")
		}
		comum := strings.Join(c.Onde, " AND ")
		nComum := len(c.Args)

		var fatos []fatoDRE
		if porCompetencia {
			c.Add("l.competencia >= ?", ini)
			c.Add("l.competencia <= ?", fimDia)
			// FIN-04: a conta a pagar da fatura do cartão não é despesa (a despesa são os itens da fatura, lidos mais abaixo)
			fatos, err = fatosLancamentos(ctx, tx, `l.competencia`, `l.valor + l.juros - l.desconto`, strings.Join(c.Onde, " AND ")+" AND l.origem <> '"+origemFatura+"'", c.Args)
			if err != nil {
				return err
			}
		} else {
			c.Args = c.Args[:nComum]
		}
		cb := db.NovasCondicoes().ComArgs(c.Args[:nComum]...) // as condições comuns, mais o período da baixa
		janela := " AND b.data >= " + cb.Param(ini) + " AND b.data <= " + cb.Param(fimDia)
		bargs := cb.Args
		fb, err := fatosBaixas(ctx, tx, comum+janela+" AND l.origem <> '"+origemFatura+"'", bargs)
		if err != nil {
			return err
		}
		// FIN-04: o pagamento da fatura do cartão só entra com o que é próprio da baixa (juros, multa, desconto e tarifa): o valor principal é a
		// despesa dos itens, que a DRE já conta pelo item
		fbFatura, err := fatosBaixas(ctx, tx, comum+janela+" AND l.origem = '"+origemFatura+"'", bargs)
		if err != nil {
			return err
		}
		for i := range fbFatura {
			fbFatura[i].total = decimal.Zero
		}
		fb = append(fb, fbFatura...)
		if porCompetencia { // o valor principal já veio dos lançamentos; da baixa só entra o que é dela
			for i := range fb {
				fb[i].total = decimal.Zero
			}
		}
		fatos = append(fatos, fb...)
		lojasCartao, filtrarCartao, err := perms.FiltroLojas(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		fcartao, err := fatosCartao(ctx, tx, porCompetencia, ini, fimDia, lojasCartao, filtrarCartao, fl.Situacao)
		if err != nil {
			return err
		}
		fatos = append(fatos, fcartao...)

		// acumula por categoria e mês
		porCat := map[uuid.UUID][]decimal.Decimal{}
		fora := make([]decimal.Decimal, len(meses))
		padrao := map[string]uuid.UUID{}
		for _, c := range cats {
			if c.padrao != "" {
				padrao[c.padrao] = c.id
			}
		}
		// resolve diz a categoria que recebe a linha (e se ela aparece na DRE)
		resolve := func(id uuid.UUID) (uuid.UUID, bool) {
			c, ok := cats[id]
			if !ok || !c.ativo {
				return uuid.Nil, false
			}
			if c.temPai {
				if p, ok := cats[c.parent]; !ok || !p.ativo {
					return uuid.Nil, false
				}
			}
			return id, true
		}
		permitida := func(id uuid.UUID) bool {
			if categoria == nil {
				return true
			}
			c := cats[id]
			return id == *categoria || (c.temPai && c.parent == *categoria)
		}
		var parcelas []parcelaDRE
		soma := func(ft fatoDRE, componente string, plano, cat uuid.UUID, ok bool, mes int, v decimal.Decimal, centroLinha *uuid.UUID) {
			if v.IsZero() || mes < 0 || mes >= len(meses) {
				return
			}
			if centro != nil && (centroLinha == nil || *centroLinha != *centro) {
				return
			}
			if ok && !permitida(cat) {
				return
			}
			if !ok {
				if categoria != nil {
					return
				}
				cat = uuid.Nil
			}
			if detalhar != nil {
				parcelas = append(parcelas, parcelaDRE{cat: cat, mes: mes, origem: ft.origem, id: ft.id, componente: componente, plano: plano, v: v})
			}
			if !ok {
				fora[mes] = fora[mes].Add(v)
				return
			}
			if porCat[cat] == nil {
				porCat[cat] = make([]decimal.Decimal, len(meses))
			}
			porCat[cat][mes] = porCat[cat][mes].Add(v)
		}
		for _, ft := range fatos {
			sinal := decimal.NewFromInt(1)
			if ft.tipo == Pagar {
				sinal = sinal.Neg()
			}
			mes := indiceMes(ini, ft.data)
			pesos := ft.pesos()
			// valor principal: na categoria da conta do plano
			if v := ft.total; !v.IsZero() {
				for i, parte := range repartir(v, pesos) {
					l := ft.linhas[i]
					cat, ok := resolve(planoCat[l.plano])
					soma(ft, "valor", l.plano, cat, ok, mes, parte.Mul(sinal), l.centro)
				}
			}
			// o que é próprio da baixa: categorias padrão
			extras := []struct {
				componente    string
				padrao        string
				v             decimal.Decimal
				sinal         decimal.Decimal
				plano, centro *uuid.UUID
			}{
				{"juros", "juros_recebidos", ft.juros, sinal, ft.jurosPlano, ft.jurosCentro}, // receber: juros recebidos (+); pagar: juros pagos (-)
				{"desconto", "descontos_recebidos", ft.desconto, sinal.Neg(), ft.descPlano, ft.descCentro},
				{"tarifa", "tarifas_bancarias", ft.tarifa, decimal.NewFromInt(-1), ft.tarPlano, ft.tarCentro},
			}
			if ft.tipo == Pagar {
				extras[0].padrao = "juros_pagos"
			} else {
				extras[1].padrao = "descontos_concedidos"
			}
			for _, e := range extras {
				if e.v.IsZero() {
					continue
				}
				if e.plano != nil { // classificada na baixa: vai inteira para a conta escolhida (e o centro dela), sem o rateio do lançamento
					cat, ok := resolve(planoCat[*e.plano])
					soma(ft, e.componente, *e.plano, cat, ok, mes, e.v.Mul(e.sinal), e.centro)
					continue
				}
				for i, parte := range repartir(e.v, pesos) {
					cat, ok := resolve(padrao[e.padrao])
					soma(ft, e.componente, ft.linhas[i].plano, cat, ok, mes, parte.Mul(e.sinal), ft.linhas[i].centro)
				}
			}
		}

		out.Linhas, out.Resultado = montarLinhasDRE(cats, porCat, len(meses))
		out.ForaDRE = make([]string, len(meses))
		tot := decimal.Zero
		for i, v := range fora {
			out.ForaDRE[i] = num.S2(v)
			tot = tot.Add(v)
		}
		out.ForaDRETotal = num.S2(tot)
		if detalhar != nil {
			return detalhar(tx, out, parcelas)
		}
		return nil
	})
	return out, err
}

func carregarCategorias(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]catDRE, error) {
	rows, err := tx.Query(ctx, `SELECT id, parent_id, nome, tipo, coalesce(padrao,''), ativo, ordem FROM categorias_dre`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]catDRE{}
	for rows.Next() {
		var c catDRE
		var pai *uuid.UUID
		if err := rows.Scan(&c.id, &pai, &c.nome, &c.tipo, &c.padrao, &c.ativo, &c.ordem); err != nil {
			return nil, err
		}
		if pai != nil {
			c.parent, c.temPai = *pai, true
		}
		out[c.id] = c
	}
	return out, rows.Err()
}

// carregarPlanoCategoria devolve a categoria da DRE de cada conta do plano (Nil = não mostrar na DRE).
func carregarPlanoCategoria(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id, coalesce(categoria_dre_id, '00000000-0000-0000-0000-000000000000'::uuid) FROM plano_contas`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]uuid.UUID{}
	for rows.Next() {
		var p, c uuid.UUID
		if err := rows.Scan(&p, &c); err != nil {
			return nil, err
		}
		out[p] = c
	}
	return out, rows.Err()
}

// fatosLancamentos lê os lançamentos (com as linhas do rateio) que casam com a condição. A data e o total vêm de colunas SQL.
func fatosLancamentos(ctx context.Context, tx pgx.Tx, colData, colTotal, where string, args []any) ([]fatoDRE, error) {
	// x:ok sql: colData/colTotal são literais passados pelos chamadores (fluxo, orcamento, dre); where com $n
	rows, err := tx.Query(ctx, `SELECT l.id, l.tipo, `+colData+`, `+colTotal+`, l.plano_conta_id, l.centro_custo_id, r.plano_conta_id, r.centro_custo_id, r.percentual
		FROM lancamentos l JOIN situacoes_financeiro s ON s.id = l.situacao_id
		LEFT JOIN lancamento_rateios r ON r.lancamento_id = l.id
		WHERE `+where+` ORDER BY l.id, r.ordem`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return lerFatos(rows, false)
}

// fatosBaixas lê as baixas não estornadas (com as linhas do rateio do lançamento) que casam com a condição.
func fatosBaixas(ctx context.Context, tx pgx.Tx, where string, args []any) ([]fatoDRE, error) {
	// x:ok sql: where/cond montado só com fragmentos literais e placeholders $n (valores em args)
	rows, err := tx.Query(ctx, `SELECT b.id, l.tipo, b.data, b.valor, l.plano_conta_id, l.centro_custo_id, r.plano_conta_id, r.centro_custo_id, r.percentual,
			b.juros + b.multa, b.desconto, b.tarifa,
			b.juros_plano_id, b.juros_centro_id, b.desconto_plano_id, b.desconto_centro_id, b.tarifa_plano_id, b.tarifa_centro_id
		FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id JOIN situacoes_financeiro s ON s.id = l.situacao_id
		LEFT JOIN lancamento_rateios r ON r.lancamento_id = l.id
		WHERE b.estornada_em IS NULL AND `+where+` ORDER BY b.id, r.ordem`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return lerFatos(rows, true)
}

func lerFatos(rows pgx.Rows, baixa bool) ([]fatoDRE, error) {
	var out []fatoDRE
	var atual uuid.UUID
	for rows.Next() {
		var id, plano uuid.UUID
		var centro, rPlano, rCentro *uuid.UUID
		var rPct *decimal.Decimal
		ft := fatoDRE{}
		dest := []any{&id, &ft.tipo, &ft.data, &ft.total, &plano, &centro, &rPlano, &rCentro, &rPct}
		if baixa {
			dest = append(dest, &ft.juros, &ft.desconto, &ft.tarifa, &ft.jurosPlano, &ft.jurosCentro, &ft.descPlano, &ft.descCentro, &ft.tarPlano, &ft.tarCentro)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		ft.id, ft.origem = id, origemDRELancamento
		if baixa {
			ft.origem = origemDREBaixa
		}
		linha := linhaFato{plano: plano, centro: centro, pct: decimal.NewFromInt(100)}
		if rPlano != nil && rPct != nil {
			linha = linhaFato{plano: *rPlano, centro: rCentro, pct: *rPct}
		}
		if len(out) > 0 && id == atual {
			out[len(out)-1].linhas = append(out[len(out)-1].linhas, linha)
			continue
		}
		atual = id
		ft.linhas = []linhaFato{linha}
		out = append(out, ft)
	}
	return out, rows.Err()
}

// montarLinhasDRE ordena os grupos, soma as linhas e acumula os totalizadores. Devolve também o resultado final.
func montarLinhasDRE(cats map[uuid.UUID]catDRE, porCat map[uuid.UUID][]decimal.Decimal, n int) ([]DRELinha, string) {
	var grupos []catDRE
	filhas := map[uuid.UUID][]catDRE{}
	for _, c := range cats {
		if c.temPai {
			filhas[c.parent] = append(filhas[c.parent], c)
		} else {
			grupos = append(grupos, c)
		}
	}
	ordenar := func(l []catDRE) {
		for i := 1; i < len(l); i++ {
			for j := i; j > 0 && (l[j].ordem < l[j-1].ordem || (l[j].ordem == l[j-1].ordem && l[j].nome < l[j-1].nome)); j-- {
				l[j], l[j-1] = l[j-1], l[j]
			}
		}
	}
	ordenar(grupos)
	zeros := func() []decimal.Decimal { return make([]decimal.Decimal, n) }
	fmtLinha := func(c catDRE, nivel int, grupo *uuid.UUID, v []decimal.Decimal, sintetica bool) DRELinha {
		id := c.id
		l := DRELinha{ID: &id, GrupoID: grupo, Nivel: nivel, Nome: c.nome, Tipo: c.tipo, Padrao: c.padrao, Sintetica: sintetica, Valores: make([]string, n)}
		if sintetica {
			l.ID, l.Nome, l.Padrao = nil, "Outras contas vinculadas ao grupo", ""
		}
		tot := decimal.Zero
		for i := range v {
			l.Valores[i] = num.S2(v[i])
			tot = tot.Add(v[i])
		}
		l.Total = num.S2(tot)
		return l
	}
	somar := func(a, b []decimal.Decimal) []decimal.Decimal {
		for i := range a {
			a[i] = a[i].Add(b[i])
		}
		return a
	}
	linhas := []DRELinha{}
	acumulado := zeros()
	for _, g := range grupos {
		if !g.ativo {
			continue
		}
		if g.tipo == "totalizador" {
			linhas = append(linhas, fmtLinha(g, 1, nil, append([]decimal.Decimal{}, acumulado...), false))
			continue
		}
		proprio := porCat[g.id]
		if proprio == nil {
			proprio = zeros()
		}
		total := append([]decimal.Decimal{}, proprio...)
		fl := filhas[g.id]
		ordenar(fl)
		var sub []DRELinha
		gid := g.id
		for _, c := range fl {
			if !c.ativo {
				continue
			}
			v := porCat[c.id]
			if v == nil {
				v = zeros()
			}
			total = somar(total, v)
			sub = append(sub, fmtLinha(c, 2, &gid, v, false))
		}
		linhas = append(linhas, fmtLinha(g, 1, nil, total, false))
		if len(sub) > 0 {
			zero := true
			for _, v := range proprio {
				if !v.IsZero() {
					zero = false
				}
			}
			if !zero {
				linhas = append(linhas, fmtLinha(g, 2, &gid, proprio, true))
			}
			linhas = append(linhas, sub...)
		}
		acumulado = somar(acumulado, total)
	}
	res := decimal.Zero
	for _, v := range acumulado {
		res = res.Add(v)
	}
	return linhas, num.S2(res)
}
