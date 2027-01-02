package painel

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/vendas"
)

// Widgets de venda. Todos partem do mesmo filtro do relatório de vendas (período, lojas do usuário, vendedor), então
// os números batem com os relatórios. Sem vendas.comissoes.todos, o filtro de vendedor é o do próprio usuário.

func (c *contexto) filtrosVendas(de, ate string) map[string]string {
	f := map[string]string{"de": de, "ate": ate, "detalhado": "nao"}
	if v := c.vendedor(); v != "" {
		f["vendedor_id"] = v
	}
	return f
}

type resVendas struct {
	total, custo, lucro decimal.Decimal
	qtd                 int
	formas              []relatorios.RelatorioCartao
}

func cartao(cs []relatorios.RelatorioCartao, rotulo string) (decimal.Decimal, bool) {
	for _, ct := range cs {
		if ct.Rotulo == rotulo {
			return num.DecOuZero(ct.Valor), true
		}
	}
	return decimal.Zero, false
}

// resumoVendas devolve os cartões do relatório de vendas (valor, custos, lucro, quantidade e formas). Com os resumos ativos da
// empresa (D-10) lê resumo_vendas_dia e resumo_vendas_dia_forma; desligado (o padrão), roda o relatório de vendas sem linhas.
func (s *Service) resumoVendas(c *contexto, de, ate string) (resVendas, error) {
	var r resVendas
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		ativo, err := c.resumosAtivos(tx)
		if err != nil {
			return err
		}
		if ativo {
			r, err = s.resumoVendasDoResumo(c, tx, de, ate)
			return err
		}
		out, err := s.rel.RodarEmTx(c.ctx, tx, "vendas", c.filtrosVendas(de, ate), c.lojas, c.filtrar, "", false, 1)
		if err != nil {
			return err
		}
		r.total, _ = cartao(out.Cartoes, "Valor total")
		r.custo, _ = cartao(out.Cartoes, "Custos")
		r.lucro, _ = cartao(out.Cartoes, "Lucro")
		r.qtd = out.Total
		r.formas = out.Pagamentos
		return nil
	})
	return r, err
}

// resumoVendasDoResumo é o resumoVendas dos resumos por dia: o mesmo resultado do relatório, sem somar os pedidos a cada abertura.
func (s *Service) resumoVendasDoResumo(c *contexto, tx pgx.Tx, de, ate string) (resVendas, error) {
	var r resVendas
	verCustos, err := s.rel.PermissaoVendas(c.ctx) // as mesmas permissões que RodarEmTx confere
	if err != nil {
		return r, err
	}
	where, args := c.condResumoVendas(de, ate)
	var total, custos, qtd string
	if err := tx.QueryRow(c.ctx, `SELECT coalesce(sum(r.total),0)::text, coalesce(sum(r.custo),0)::text, coalesce(sum(r.qtd),0)::text FROM resumo_vendas_dia r WHERE `+where, args...).Scan(&total, &custos, &qtd); err != nil {
		return r, err
	}
	t, cu := num.DecOuZero(total), num.DecOuZero(custos)
	r.total, r.qtd = num.DecOuZero(t.StringFixed(2)), int(num.DecOuZero(qtd).IntPart())
	if verCustos { // sem relatorios.custos.ver os cartões de custo e lucro não existem (ficam zero)
		r.custo, r.lucro = num.DecOuZero(cu.StringFixed(2)), num.DecOuZero(t.Sub(cu).StringFixed(2))
	}
	// HAVING: a forma de vendas que se anularam no período (resumo zerado) não aparece, como no relatório, que só lista forma com parcela
	rows, err := tx.Query(c.ctx, `SELECT coalesce(f.nome,'Não informado'), sum(r.valor)::text FROM resumo_vendas_dia_forma r
		LEFT JOIN formas_pagamento f ON f.id = r.forma_id WHERE `+where+` GROUP BY 1 HAVING sum(r.valor) <> 0 ORDER BY sum(r.valor) DESC, 1`, args...)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	r.formas = []relatorios.RelatorioCartao{}
	soma := decimal.Zero
	for rows.Next() {
		var nome, val string
		if err := rows.Scan(&nome, &val); err != nil {
			return r, err
		}
		n := num.DecOuZero(val).Round(2)
		soma = soma.Add(n)
		r.formas = append(r.formas, relatorios.RelatorioCartao{Rotulo: nome, Valor: n.StringFixed(2)})
	}
	if err := rows.Err(); err != nil {
		return r, err
	}
	// Compensa o arredondamento do rateio para as formas fecharem com o total (como o relatório de vendas faz).
	if n := len(r.formas); n > 0 {
		r.formas[n-1].Valor = num.DecOuZero(r.formas[n-1].Valor).Add(t.Sub(soma)).StringFixed(2)
	}
	return r, nil
}

// condResumoVendas monta o filtro do resumo por dia: período, lojas do escopo e vendedor (como filtrosVendas).
func (c *contexto) condResumoVendas(de, ate string) (string, []any) {
	b := &db.Condicoes{}
	b.AddArgs("r.dia BETWEEN ?1::date AND ?2::date", de, ate)
	if c.filtrar {
		lojas := c.lojas
		if lojas == nil {
			lojas = []uuid.UUID{}
		}
		b.Add("r.loja_id = ANY(?::uuid[])", lojas)
	}
	if id, err := uuid.Parse(c.vendedor()); err == nil {
		b.Add("r.vendedor_id = ?", id)
	}
	return strings.Join(b.Onde, " AND "), b.Args
}

type acum struct {
	valor decimal.Decimal
	qtd   int
}

const fromVendas = ` FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id`

// Fichas das expressões de vendasPor: o chamador escreve a expressão uma vez, com estas fichas, e cada caminho (pedidos ou
// resumo por dia) as troca pelas colunas do próprio alias.
const (
	fichaDia      = "$dia"      // data da venda
	fichaLoja     = "$loja"     // loja do pedido
	fichaVendedor = "$vendedor" // vendedor (nulo quando a venda não tem)
)

// fichasPara troca as fichas de uma expressão pelas colunas do alias de cada caminho.
func fichasPara(sql, dia, loja, vendedor string) string {
	return strings.NewReplacer(fichaDia, dia, fichaLoja, loja, fichaVendedor, vendedor).Replace(sql)
}

// vendasPor agrega as vendas do período por uma expressão SQL fixa (dia, mês, dia da semana, loja…), escrita com as fichas acima.
// Com os resumos ativos da empresa (D-10) lê resumo_vendas_dia; desligado (o padrão), lê os pedidos como antes. A chave é o texto da expressão.
func (s *Service) vendasPor(c *contexto, de, ate, expr, juncao string) (map[string]acum, error) {
	out := map[string]acum{}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		ativo, err := c.resumosAtivos(tx)
		if err != nil {
			return err
		}
		var q string
		var args []any
		if ativo {
			var where string
			where, args = c.condResumoVendas(de, ate)
			q = `SELECT ` + fichasPara(expr, "r.dia", "r.loja_id", "nullif(r.vendedor_id, '00000000-0000-0000-0000-000000000000'::uuid)") +
				`, coalesce(sum(r.total),0)::text, coalesce(sum(r.qtd),0)::int FROM resumo_vendas_dia r` + fichasPara(juncao, "r.dia", "r.loja_id", "r.vendedor_id") + ` WHERE ` + where + ` GROUP BY 1`
		} else {
			var where string
			where, args, err = relatorios.CondicoesVendas(c.ctx, tx, c.filtrosVendas(de, ate), c.lojas, c.filtrar)
			if err != nil {
				return err
			}
			q = `SELECT ` + fichasPara(expr, "p.data_venda", "p.loja_id", "p.vendedor_id") + `, coalesce(sum(p.total),0)::text, count(*)::int` + fromVendas +
				fichasPara(juncao, "p.data_venda", "p.loja_id", "p.vendedor_id") + ` WHERE ` + where + ` GROUP BY 1`
		}
		// x:ok sql: expr/juncao são literais fixos dos chamadores do pacote (dia, mês, loja…); where com $n
		rows, err := tx.Query(c.ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k, v string
			var n int
			if err := rows.Scan(&k, &v, &n); err != nil {
				return err
			}
			out[k] = acum{num.DecOuZero(v), n}
		}
		return rows.Err()
	})
	return out, err
}

func agrupamentoAuto(de, ate, escolha string) string {
	if escolha == "dia" || escolha == "mes" {
		return escolha
	}
	if parseData(ate).Sub(parseData(de)).Hours()/24 > 92 {
		return "mes"
	}
	return "dia"
}

// sequencia lista as chaves de cada dia (AAAA-MM-DD) ou mês (AAAA-MM) do período, sem buracos.
func sequencia(de, ate, agrup string) []string {
	var out []string
	d, e := parseData(de), parseData(ate)
	if agrup == "mes" {
		for m := br.InicioMesEm(d, time.UTC); !m.After(e); m = m.AddDate(0, 1, 0) {
			out = append(out, m.Format("2006-01"))
		}
		return out
	}
	for ; !d.After(e); d = d.AddDate(0, 0, 1) {
		out = append(out, d.Format("2006-01-02"))
	}
	return out
}

func rotuloPonto(x, agrup string) string {
	if agrup == "mes" {
		t, _ := time.Parse("2006-01", x)
		return t.Format("01/2006")
	}
	t, _ := br.DataISO(x)
	return t.Format("02/01")
}

func (s *Service) vendasNoTempo(c *contexto, de, ate, agrup string) ([]string, map[string]acum, error) {
	expr := fichaDia + "::text"
	if agrup == "mes" {
		expr = "to_char(" + fichaDia + ", 'YYYY-MM')"
	}
	m, err := s.vendasPor(c, de, ate, expr, "")
	return sequencia(de, ate, agrup), m, err
}

func runKPIVendas(s *Service, c *contexto) (any, error) {
	atual, err := s.resumoVendas(c, c.de, c.ate)
	if err != nil {
		return nil, err
	}
	var ant *resVendas
	if c.cmpDe != "" {
		a, err := s.resumoVendas(c, c.cmpDe, c.cmpAte)
		if err != nil {
			return nil, err
		}
		ant = &a
	}
	valor := func(r resVendas) decimal.Decimal {
		switch c.def.Tipo {
		case "kpi_vendas":
			return decimal.NewFromInt(int64(r.qtd))
		case "kpi_ticket":
			if r.qtd == 0 {
				return decimal.Zero
			}
			return r.total.Div(decimal.NewFromInt(int64(r.qtd))).Round(2)
		case "kpi_lucro":
			return r.lucro
		}
		return r.total
	}
	k := PainelKPI{Formato: "dinheiro"}
	v := valor(atual)
	switch c.def.Tipo {
	case "kpi_vendas":
		k.Formato, k.Valor = "numero", v.String()
	default:
		k.Valor = s2(v)
	}
	if ant != nil {
		a := valor(*ant)
		k.Anterior = s2(a)
		if k.Formato == "numero" {
			k.Anterior = a.String()
		}
		k.VariacaoPct = variacao(v, a)
	}
	switch c.def.Tipo {
	case "kpi_faturamento":
		k.Detalhe = texto.Plural(int(atual.qtd), "venda", "vendas")
	case "kpi_ticket":
		k.Detalhe = texto.Plural(int(atual.qtd), "venda", "vendas")
	case "kpi_lucro":
		k.Venda, k.Custo = s2(atual.total), s2(atual.custo)
		markup, margem := "—", "—"
		if !atual.custo.IsZero() {
			k.MarkupPct = atual.lucro.Div(atual.custo).Mul(decimal.NewFromInt(100)).StringFixed(2)
			k.MargemPct = k.MarkupPct // compatibilidade com consumidores existentes
			markup = br.Moeda(k.MarkupPct) + "%"
		}
		if !atual.custo.IsZero() && !atual.total.IsZero() {
			k.MargemVendaPct = atual.lucro.Div(atual.total).Mul(decimal.NewFromInt(100)).StringFixed(2)
			margem = br.Moeda(k.MargemVendaPct) + "%"
		}
		if !atual.custo.IsZero() || !atual.total.IsZero() {
			k.Detalhe = "Markup " + markup + " · Margem " + margem
		}
	}
	if (c.def.Tipo == "kpi_faturamento" || c.def.Tipo == "kpi_vendas") && c.opt("minigrafico", "area") != "nenhum" {
		agrup := agrupamentoAuto(c.de, c.ate, "auto")
		chaves, m, err := s.vendasNoTempo(c, c.de, c.ate, agrup)
		if err != nil {
			return nil, err
		}
		for _, x := range chaves {
			y := s2(m[x].valor)
			if c.def.Tipo == "kpi_vendas" {
				y = strconv.Itoa(m[x].qtd)
			}
			k.Serie = append(k.Serie, PainelPonto{X: x, Y: y})
		}
	}
	return k, nil
}

func runVendasTempo(s *Service, c *contexto) (any, error) {
	agrup := agrupamentoAuto(c.de, c.ate, c.opt("agrupar", "auto"))
	chaves, m, err := s.vendasNoTempo(c, c.de, c.ate, agrup)
	if err != nil {
		return nil, err
	}
	var chavesAnt []string
	var mAnt map[string]acum
	if c.cmpDe != "" {
		if chavesAnt, mAnt, err = s.vendasNoTempo(c, c.cmpDe, c.cmpAte, agrup); err != nil {
			return nil, err
		}
	}
	qtd := c.opt("metrica", "faturamento") == "vendas"
	fmtv := func(a acum) string {
		if qtd {
			return strconv.Itoa(a.qtd)
		}
		return s2(a.valor)
	}
	out := PainelSerie{Formato: "dinheiro", Agrupamento: agrup, Pontos: make([]PainelPontoSerie, 0, len(chaves))}
	if qtd {
		out.Formato = "numero"
	}
	total, totalQtd := decimal.Zero, 0
	for i, x := range chaves {
		p := PainelPontoSerie{X: x, Rotulo: rotuloPonto(x, agrup), Valor: fmtv(m[x])}
		if i < len(chavesAnt) {
			p.Anterior = fmtv(mAnt[chavesAnt[i]])
		}
		total, totalQtd = total.Add(m[x].valor), totalQtd+m[x].qtd
		out.Pontos = append(out.Pontos, p)
	}
	out.TotalPeriodo = s2(total)
	if qtd {
		out.TotalPeriodo = strconv.Itoa(totalQtd)
	}
	return out, nil
}

func runFaturamentoLoja(s *Service, c *contexto) (any, error) {
	const juncao = ` JOIN lojas lj ON lj.id = ` + fichaLoja
	expr := `lj.id::text || '|' || lj.nome`
	m, err := s.vendasPor(c, c.de, c.ate, expr, juncao)
	if err != nil {
		return nil, err
	}
	var mAnt map[string]acum
	if c.cmpDe != "" {
		if mAnt, err = s.vendasPor(c, c.cmpDe, c.cmpAte, expr, juncao); err != nil {
			return nil, err
		}
	}
	out := PainelSerie{Formato: "dinheiro", Agrupamento: "loja", Pontos: []PainelPontoSerie{}}
	total := decimal.Zero
	for k, a := range m {
		id, nome := splitLoja(k)
		p := PainelPontoSerie{ID: id, X: id, Rotulo: nome, Valor: s2(a.valor)}
		if mAnt != nil {
			p.Anterior = s2(mAnt[k].valor)
		}
		total = total.Add(a.valor)
		out.Pontos = append(out.Pontos, p)
	}
	ordenarPontos(out.Pontos)
	out.TotalPeriodo = s2(total)
	return out, nil
}

func splitLoja(k string) (string, string) {
	for i := 0; i < len(k); i++ {
		if k[i] == '|' {
			return k[:i], k[i+1:]
		}
	}
	return "", k
}

// ordenarPontos põe o maior valor primeiro (empate pelo rótulo, para a ordem ser estável).
func ordenarPontos(p []PainelPontoSerie) {
	for i := 1; i < len(p); i++ {
		for j := i; j > 0; j-- {
			a, b := num.DecOuZero(p[j-1].Valor), num.DecOuZero(p[j].Valor)
			if a.LessThan(b) || (a.Equal(b) && p[j-1].Rotulo > p[j].Rotulo) {
				p[j-1], p[j] = p[j], p[j-1]
			} else {
				break
			}
		}
	}
}

var diasSemana = []string{"Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"}

func runDiaSemana(s *Service, c *contexto) (any, error) {
	const expr = `extract(dow FROM ` + fichaDia + `)::int::text`
	m, err := s.vendasPor(c, c.de, c.ate, expr, "")
	if err != nil {
		return nil, err
	}
	var mAnt map[string]acum
	if c.cmpDe != "" {
		if mAnt, err = s.vendasPor(c, c.cmpDe, c.cmpAte, expr, ""); err != nil {
			return nil, err
		}
	}
	qtd := c.opt("metrica", "faturamento") == "vendas"
	fmtv := func(a acum) string {
		if qtd {
			return strconv.Itoa(a.qtd)
		}
		return s2(a.valor)
	}
	out := PainelSerie{Formato: "dinheiro", Agrupamento: "dia_semana", Pontos: make([]PainelPontoSerie, 0, 7)}
	if qtd {
		out.Formato = "numero"
	}
	for i := 0; i < 7; i++ {
		k := strconv.Itoa(i)
		p := PainelPontoSerie{ID: k, X: k, Rotulo: diasSemana[i], Valor: fmtv(m[k])}
		if mAnt != nil {
			p.Anterior = fmtv(mAnt[k])
		}
		out.Pontos = append(out.Pontos, p)
	}
	return out, nil
}

func runFormas(s *Service, c *contexto) (any, error) {
	atual, err := s.resumoVendas(c, c.de, c.ate)
	if err != nil {
		return nil, err
	}
	var ant map[string]string
	if c.cmpDe != "" {
		a, err := s.resumoVendas(c, c.cmpDe, c.cmpAte)
		if err != nil {
			return nil, err
		}
		ant = map[string]string{}
		for _, f := range a.formas {
			ant[f.Rotulo] = f.Valor
		}
	}
	out := PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}, Total: s2(atual.total)}
	for _, f := range atual.formas {
		it := PainelItemRanking{Rotulo: f.Rotulo, Valor: f.Valor}
		if ant != nil {
			it.Anterior = s2(num.DecOuZero(ant[f.Rotulo]))
		}
		out.Itens = append(out.Itens, it)
	}
	return out, nil
}

func topo(c *contexto) int {
	n, _ := strconv.Atoi(c.opt("topo", "5"))
	if n <= 0 {
		n = 5
	}
	return n
}

// rankingRelatorio roda um relatório agrupado (produtos vendidos, clientes que mais compram) ordenado por uma coluna.
func (s *Service) rankingRelatorio(c *contexto, id, ordem, de, ate string, limite int) (relatorios.Saida, error) {
	var out relatorios.Saida
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		var err error
		f := c.filtrosVendas(de, ate)
		delete(f, "detalhado") // só o relatório de vendas tem esse filtro
		out, err = s.rel.RodarEmTx(c.ctx, tx, id, f, c.lojas, c.filtrar, ordem, true, limite)
		return err
	})
	return out, err
}

func runProdutosTop(s *Service, c *contexto) (any, error) {
	metrica := c.opt("metrica", "valor")
	col := map[string]string{"valor": "valor_total", "quantidade": "quantidade", "lucro": "lucro"}[metrica]
	if metrica == "lucro" && !c.verCustos {
		return nil, apperr.Forbidden("Lucro exige permissão de custos.")
	}
	return s.rankingDe(c, "produtos-vendidos", "produto", col, map[string]string{"valor_total": "Valor total", "quantidade": "Quantidade", "lucro": "Lucro"}[col], "quantidade", "valor_total")
}

func runClientesTop(s *Service, c *contexto) (any, error) {
	col := map[string]string{"valor": "valor_total", "quantidade": "quantidade"}[c.opt("metrica", "valor")]
	return s.rankingDe(c, "clientes-que-mais-compram", "cliente", col, map[string]string{"valor_total": "Valor total", "quantidade": "Quantidade"}[col], "quantidade", "valor_total")
}

// rankingDe monta o ranking a partir de um relatório: rotulo e coluna principal; secundária é a outra métrica.
func (s *Service) rankingDe(c *contexto, rel, colRotulo, col, cartaoRotulo, qtdCol, valCol string) (any, error) {
	atual, err := s.rankingRelatorio(c, rel, col, c.de, c.ate, topo(c))
	if err != nil {
		return nil, err
	}
	var ant map[string]string
	if c.cmpDe != "" {
		a, err := s.rankingRelatorio(c, rel, col, c.cmpDe, c.cmpAte, 500)
		if err != nil {
			return nil, err
		}
		ant = map[string]string{}
		for _, l := range a.Linhas {
			ant[l[colRotulo]] = l[col]
		}
	}
	sec := qtdCol
	if col == qtdCol {
		sec = valCol
	}
	out := PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}}
	if col == qtdCol {
		out.Formato = "numero"
	}
	if t, ok := cartao(atual.Cartoes, cartaoRotulo); ok {
		out.Total = t.String()
		if col != qtdCol {
			out.Total = s2(t)
		}
	}
	for _, l := range atual.Linhas {
		it := PainelItemRanking{Rotulo: l[colRotulo], Valor: l[col], Secundario: l[sec]}
		it.item, _ = uuid.Parse(l["_item"]) // só o ranking de produtos traz o id
		if ant != nil {
			it.Anterior = ant[l[colRotulo]]
			if it.Anterior == "" {
				it.Anterior = "0"
			}
		}
		out.Itens = append(out.Itens, it)
	}
	if rel == "produtos-vendidos" {
		err = s.db.Tx(c.ctx, func(tx pgx.Tx) error {
			return anexo.PreencherFotos(c.ctx, tx, out.Itens, func(x *PainelItemRanking) (uuid.UUID, **uuid.UUID) { return x.item, &x.FotoID })
		})
	}
	return out, err
}

// comissoes soma o relatório de comissões nas lojas do escopo (o relatório aceita uma loja por vez).
func (s *Service) comissoes(c *contexto, de, ate string, vendedor uuid.UUID) (map[uuid.UUID]*comissaoAcum, decimal.Decimal, error) {
	porVend := map[uuid.UUID]*comissaoAcum{}
	total := decimal.Zero
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		lojas := []string{"todas"}
		if c.filtrar {
			lojas = lojas[:0]
			for _, l := range c.lojas {
				lojas = append(lojas, l.String())
			}
		}
		for _, loja := range lojas {
			fl := vendas.FiltroComissoes{De: de, Ate: ate, LojaID: loja}
			if vendedor != uuid.Nil {
				fl.VendedorID = vendedor.String()
			}
			r, err := vendas.ComissoesTx(c.ctx, tx, fl)
			if err != nil {
				return err
			}
			for _, v := range r.Vendedores {
				a := porVend[v.VendedorID]
				if a == nil {
					a = &comissaoAcum{nome: v.Nome}
					porVend[v.VendedorID] = a
				}
				a.base, a.comissao = a.base.Add(num.DecOuZero(v.Base)), a.comissao.Add(num.DecOuZero(v.Comissao))
				total = total.Add(num.DecOuZero(v.Comissao))
			}
		}
		return nil
	})
	return porVend, total, err
}

type comissaoAcum struct {
	nome           string
	base, comissao decimal.Decimal
}

func runKPIComissao(s *Service, c *contexto) (any, error) {
	if c.funcionario == nil {
		return PainelKPI{Formato: "dinheiro", Valor: "0.00", Detalhe: "Seu usuário não está vinculado a um funcionário."}, nil
	}
	_, atual, err := s.comissoes(c, c.de, c.ate, *c.funcionario)
	if err != nil {
		return nil, err
	}
	k := PainelKPI{Formato: "dinheiro", Valor: s2(atual)}
	if c.cmpDe != "" {
		_, a, err := s.comissoes(c, c.cmpDe, c.cmpAte, *c.funcionario)
		if err != nil {
			return nil, err
		}
		k.Anterior, k.VariacaoPct = s2(a), variacao(atual, a)
	}
	return k, nil
}

func runVendedores(s *Service, c *contexto) (any, error) {
	var vend uuid.UUID
	if !c.todos {
		if c.funcionario == nil {
			return PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}}, nil
		}
		vend = *c.funcionario
	}
	atual, total, err := s.comissoes(c, c.de, c.ate, vend)
	if err != nil {
		return nil, err
	}
	var ant map[uuid.UUID]*comissaoAcum
	if c.cmpDe != "" {
		if ant, _, err = s.comissoes(c, c.cmpDe, c.cmpAte, vend); err != nil {
			return nil, err
		}
	}
	out := PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}, Total: s2(total)}
	for id, a := range atual {
		it := PainelItemRanking{ID: id.String(), Rotulo: a.nome, Valor: s2(a.comissao), Secundario: s2(a.base)}
		if ant != nil {
			it.Anterior = "0.00"
			if x := ant[id]; x != nil {
				it.Anterior = s2(x.comissao)
			}
		}
		out.Itens = append(out.Itens, it)
	}
	// maior comissão primeiro; empate pelo nome
	for i := 1; i < len(out.Itens); i++ {
		for j := i; j > 0; j-- {
			a, b := num.DecOuZero(out.Itens[j-1].Valor), num.DecOuZero(out.Itens[j].Valor)
			if a.LessThan(b) || (a.Equal(b) && out.Itens[j-1].Rotulo > out.Itens[j].Rotulo) {
				out.Itens[j-1], out.Itens[j] = out.Itens[j], out.Itens[j-1]
			} else {
				break
			}
		}
	}
	return out, nil
}

func runInativos(s *Service, c *contexto) (any, error) {
	var out PainelKPI
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		r, err := s.rel.RodarEmTx(c.ctx, tx, relatorios.RelatorioInativosID, map[string]string{"vendedor_id": c.vendedor()}, c.lojas, c.filtrar, "", false, 0)
		if err != nil {
			return err
		}
		out = PainelKPI{Formato: "numero", Valor: strconv.Itoa(r.Total), Inativos: r.Inativos}
		return nil
	})
	return out, err
}

// runCarteiraRisco (LX-04): quantos clientes saíram do ritmo de compra e quanto isso vale, a mesma conta do relatório.
// A conta varre as vendas da janela inteira, então o resultado fica guardado por poucos minutos por empresa, escopo e lojas.
const carteiraTTL = 3 * time.Minute

var carteiraCache sync.Map // chave → carteiraEntrada

type carteiraEntrada struct {
	expira time.Time
	kpi    PainelKPI
}

func runCarteiraRisco(s *Service, c *contexto) (any, error) {
	p := authctx.Atual(c.ctx)
	lojas := make([]string, len(c.lojas))
	for i, l := range c.lojas {
		lojas[i] = l.String()
	}
	sort.Strings(lojas)
	// PERM-05: com o motor de acesso fora do modo compatível a carteira depende do escopo da pessoa; a chave leva a pessoa.
	escopo := ""
	if p.AcessoModos != nil {
		escopo = p.DonoID().String()
	}
	chave := fmt.Sprintf("%s|%s|%t|%s|%s", p.TenantID, c.vendedor(), c.filtrar, strings.Join(lojas, ","), escopo)
	if v, ok := carteiraCache.Load(chave); ok && s.agora().Before(v.(carteiraEntrada).expira) {
		return v.(carteiraEntrada).kpi, nil
	}
	var out PainelKPI
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		r, err := s.rel.RodarEmTx(c.ctx, tx, relatorios.RelatorioCarteiraID, map[string]string{"vendedor_id": c.vendedor()}, c.lojas, c.filtrar, "", false, 0)
		if err != nil {
			return err
		}
		out = PainelKPI{Formato: "numero", Valor: strconv.Itoa(r.Total)}
		for _, ct := range r.Cartoes {
			if ct.Rotulo == "Valor em risco" {
				out.Detalhe = "R$ " + br.Moeda(ct.Valor) + " em risco"
			}
		}
		return nil
	})
	if err == nil {
		carteiraCache.Store(chave, carteiraEntrada{expira: s.agora().Add(carteiraTTL), kpi: out})
	}
	return out, err
}
