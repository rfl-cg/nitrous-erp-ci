package relatorios

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// LX-14g: comparar lojas lado a lado. Cada linha é uma loja que o usuário pode ver (perms.FiltroLojas), com vendas, receita,
// ticket médio, sobra e margem do período (a mesma consulta do relatório «Sobra por pedido», sqlSobra, agrupada por loja),
// o valor do estoque a custo (o custo por loja da posição de estoque, custoLoja) e a inadimplência (o saldo vencido do
// contas a receber, financeiro.SaldoSQL), mais a variação sobre o período de comparação (Comparacao, a mesma do painel).

type lojaComparada struct {
	id                          uuid.UUID
	nome                        string
	ativa                       bool
	vendas, vendasAnt           int
	receita, receitaAnt         decimal.Decimal
	sobra, sobraAnt             decimal.Decimal
	estoque, atraso             decimal.Decimal
	temEstoque, temInadimplente bool
}

func compararLojas() *Def {
	return &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, LojaPadrao: "todas", PeriodoMes: true, Run: rodarLojas,
		Info: RelatorioInfo{ID: "lojas", Grupo: GrupoVendas, Titulo: "Comparar lojas", Descricao: "Vendas, ticket médio, margem, estoque e inadimplência de cada loja no período, com a variação sobre o período de comparação.",
			OrdemPadrao: "receita", OrdemDesc: true, AbreGerado: true,
			Filtros: []RelatorioFiltro{{ID: "de", Rotulo: "Data da venda de", Tipo: TipoData}, {ID: "ate", Rotulo: "Data da venda até", Tipo: TipoData},
				{ID: "comparar", Rotulo: "Comparar com", Tipo: TipoEscolha, Opcoes: []RelatorioOpcao{{"anterior", "Período anterior"}, {"ano_passado", "Mesmo período do ano passado"}, {"nenhum", "Não comparar"}}}},
			Colunas: colunasDe([]colunaDef{
				{"loja", "Loja", TipoTexto, "loja", true, false}, {"vendas", "Vendas", TipoNumero, "vendas", true, false},
				{"receita", "Receita", TipoDinheiro, "receita", true, false}, {"var_receita", "Receita vs. comparação (%)", TipoNumero, "var_receita", true, false},
				{"ticket", "Ticket médio", TipoDinheiro, "ticket", true, false},
				{"sobra", "Margem (R$)", TipoDinheiro, "sobra", true, true}, {"margem", "Margem (%)", TipoNumero, "margem", true, true}, {"var_sobra", "Margem vs. comparação (%)", TipoNumero, "var_sobra", true, true},
				{"estoque", "Estoque a custo (hoje)", TipoDinheiro, "estoque", true, true}, {"inadimplencia", "Inadimplência (hoje)", TipoDinheiro, "inadimplencia", true, false},
				{"receita_ant", "Receita na comparação", TipoDinheiro, "receita_ant", false, false}, {"vendas_ant", "Vendas na comparação", TipoNumero, "vendas_ant", false, false},
				{"ticket_ant", "Ticket médio na comparação", TipoDinheiro, "ticket_ant", false, false}, {"sobra_ant", "Margem na comparação", TipoDinheiro, "sobra_ant", false, true},
			})}}
}

// vendasLoja é o que uma loja vendeu num período: pedidos, receita e sobra.
type vendasLoja struct {
	vendas         int
	receita, sobra decimal.Decimal
}

// sobraPorLoja soma vendas, receita e sobra de cada loja no período, pela consulta da «Sobra por pedido» (sqlSobra). As Projeções (LX-14f) usam
// a mesma conta para a margem do ponto de equilíbrio.
func sobraPorLoja(ctx context.Context, tx pgx.Tx, de, ate string, lojas []uuid.UUID, filtrar bool) (map[uuid.UUID]vendasLoja, error) {
	b := &db.Condicoes{}
	if err := filtrosVenda(ctx, tx, Consulta{F: map[string]string{"de": de, "ate": ate}, Lojas: lojas, LojasFiltrar: filtrar}, b); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, sqlSobra(strings.Join(b.Onde, " AND "))+`SELECT loja_id,count(*)::int,coalesce(sum(receita),0),coalesce(sum(sobra),0) FROM v GROUP BY loja_id`, b.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]vendasLoja{}
	for rows.Next() {
		var id uuid.UUID
		var v vendasLoja
		if err := rows.Scan(&id, &v.vendas, &v.receita, &v.sobra); err != nil {
			return nil, err
		}
		out[id] = v
	}
	return out, rows.Err()
}

// vendasDoPeriodo leva as vendas de cada loja (sobraPorLoja) para as lojas comparadas, no período atual ou no de comparação.
func vendasDoPeriodo(ctx context.Context, tx pgx.Tx, de, ate string, c Consulta, destino map[uuid.UUID]*lojaComparada, ant bool) error {
	vendas, err := sobraPorLoja(ctx, tx, de, ate, c.Lojas, c.LojasFiltrar)
	if err != nil {
		return err
	}
	for id, v := range vendas {
		l := destino[id]
		if l == nil {
			continue
		}
		if ant {
			l.vendasAnt, l.receitaAnt, l.sobraAnt = v.vendas, v.receita, v.sobra
		} else {
			l.vendas, l.receita, l.sobra = v.vendas, v.receita, v.sobra
		}
	}
	return nil
}

func rodarLojas(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	var permitidas any // nil = todas as lojas
	if c.LojasFiltrar {
		ids := c.Lojas
		if ids == nil {
			ids = []uuid.UUID{}
		}
		permitidas = ids
	}
	rows, err := tx.Query(ctx, `SELECT id,nome,ativo FROM lojas WHERE ($1::uuid[] IS NULL OR id=ANY($1)) ORDER BY nome,id`, permitidas)
	if err != nil {
		return out, err
	}
	porID := map[uuid.UUID]*lojaComparada{}
	var lista []*lojaComparada
	for rows.Next() {
		l := &lojaComparada{}
		if err := rows.Scan(&l.id, &l.nome, &l.ativa); err != nil {
			rows.Close()
			return out, err
		}
		porID[l.id] = l
		lista = append(lista, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	de, ate := c.F["de"], c.F["ate"]
	if err := vendasDoPeriodo(ctx, tx, de, ate, c, porID, false); err != nil {
		return out, err
	}
	modo := c.F["comparar"]
	if modo == "" {
		modo = "anterior"
	}
	deAnt, ateAnt := Comparacao(modo, de, ate)
	comparando := deAnt != ""
	if comparando {
		if err := vendasDoPeriodo(ctx, tx, deAnt, ateAnt, c, porID, true); err != nil {
			return out, err
		}
	}
	// Estoque a custo: o custo de cada saldo é o da loja (custoLoja), como na posição de estoque. Só com permissão do estoque e
	// dos custos (sem elas a coluna nem é mostrada).
	if c.VerCustos && perms.Has(ctx, "relatorios.estoque.ver") && perms.Has(ctx, "itens.produtos.ver") {
		rs, err := tx.Query(ctx, `SELECT il.loja_id,coalesce(sum(il.atual*`+custoLoja+`),0) FROM itens i JOIN itens x ON (x.id=i.id OR x.pai_id=i.id) JOIN item_lojas il ON il.item_id=x.id
 WHERE i.tipo='produto' AND i.pai_id IS NULL AND i.deleted_at IS NULL AND `+saldoDoItemSQL+` AND ($1::uuid[] IS NULL OR il.loja_id=ANY($1)) GROUP BY il.loja_id`, permitidas)
		if err != nil {
			return out, err
		}
		for rs.Next() {
			var id uuid.UUID
			var v decimal.Decimal
			if err := rs.Scan(&id, &v); err != nil {
				rs.Close()
				return out, err
			}
			if l := porID[id]; l != nil {
				l.estoque = v
			}
		}
		rs.Close()
		if err := rs.Err(); err != nil {
			return out, err
		}
		for _, l := range lista {
			l.temEstoque = true
		}
	}
	// Inadimplência: saldo a receber vencido até hoje (fotografia de hoje, não do período).
	if perms.Has(ctx, "relatorios.financeiro.ver") && perms.Has(ctx, "financeiro.receber.ver") {
		rs, err := tx.Query(ctx, `SELECT l.loja_id,coalesce(sum(`+financeiro.SaldoSQL+`),0) FROM lancamentos l JOIN situacoes_financeiro s ON s.id=l.situacao_id
 WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo='receber' AND l.transferencia_id IS NULL AND NOT s.quitado AND l.vencimento<$2::date
 AND ($1::uuid[] IS NULL OR l.loja_id=ANY($1)) GROUP BY l.loja_id`, permitidas, br.Hoje())
		if err != nil {
			return out, err
		}
		for rs.Next() {
			var id uuid.UUID
			var v decimal.Decimal
			if err := rs.Scan(&id, &v); err != nil {
				rs.Close()
				return out, err
			}
			if l := porID[id]; l != nil {
				l.atraso = v
			}
		}
		rs.Close()
		if err := rs.Err(); err != nil {
			return out, err
		}
		for _, l := range lista {
			l.temInadimplente = true
		}
	}
	// Loja desativada só aparece se teve movimento.
	linhas := make([]map[string]string, 0, len(lista))
	var tot lojaComparada
	for _, l := range lista {
		if !l.ativa && l.vendas == 0 && l.vendasAnt == 0 && l.estoque.IsZero() && l.atraso.IsZero() {
			continue
		}
		tot.vendas += l.vendas
		tot.vendasAnt += l.vendasAnt
		tot.receita, tot.receitaAnt = tot.receita.Add(l.receita), tot.receitaAnt.Add(l.receitaAnt)
		tot.sobra, tot.sobraAnt = tot.sobra.Add(l.sobra), tot.sobraAnt.Add(l.sobraAnt)
		tot.estoque, tot.atraso = tot.estoque.Add(l.estoque), tot.atraso.Add(l.atraso)
		linhas = append(linhas, linhaLoja(l, comparando))
	}
	sort.SliceStable(linhas, func(i, j int) bool {
		a, b := linhas[i], linhas[j]
		x, okx := numero(a[c.OrdemSQL])
		y, oky := numero(b[c.OrdemSQL])
		switch {
		case okx && oky && !x.Equal(y):
			return x.LessThan(y) != c.Desc
		case okx != oky: // sem valor (ex.: sem base de comparação) vai para o fim
			return okx
		case !okx && a[c.OrdemSQL] != b[c.OrdemSQL]:
			return (a[c.OrdemSQL] < b[c.OrdemSQL]) != c.Desc
		}
		return a["loja"] < b["loja"]
	})
	out.Total = len(linhas)
	if c.Offset < len(linhas) {
		linhas = linhas[c.Offset:]
	} else {
		linhas = nil
	}
	if c.Limite > 0 && len(linhas) > c.Limite {
		linhas = linhas[:c.Limite]
	}
	out.Linhas = linhas
	m := func(d decimal.Decimal) string { return br.Moeda(d.StringFixed(2)) }
	vs := func(v, ant decimal.Decimal) string {
		if !comparando {
			return ""
		}
		if p := VariacaoPct(v, ant); p != "" {
			return fmt.Sprintf("%s%% sobre R$ %s na comparação", br.Moeda(p), m(ant))
		}
		return "sem base de comparação"
	}
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Receita", Valor: tot.receita.StringFixed(2), Tipo: "dinheiro", Detalhe: fmt.Sprintf("%d vendas · %d lojas", tot.vendas, out.Total)},
		{Rotulo: "Ticket médio", Valor: razao(tot.receita, tot.vendas).StringFixed(2), Tipo: "dinheiro", Detalhe: vsTicket(comparando, tot, m)},
		{Rotulo: "Margem", Valor: tot.sobra.StringFixed(2), Tipo: "dinheiro", Detalhe: vs(tot.sobra, tot.sobraAnt), Custo: true},
	}
	if comparando {
		out.Cartoes[0].Detalhe += " · " + vs(tot.receita, tot.receitaAnt)
	}
	return out, nil
}

func vsTicket(comparando bool, t lojaComparada, m func(decimal.Decimal) string) string {
	if !comparando {
		return ""
	}
	return "R$ " + m(razao(t.receitaAnt, t.vendasAnt)) + " na comparação"
}

func razao(v decimal.Decimal, n int) decimal.Decimal {
	if n == 0 {
		return decimal.Zero
	}
	return v.Div(decimal.NewFromInt(int64(n)))
}

func numero(s string) (decimal.Decimal, bool) {
	if s == "" {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(s)
	return d, err == nil
}

func linhaLoja(l *lojaComparada, comparando bool) map[string]string {
	margem := ""
	if l.receita.IsPositive() {
		margem = l.sobra.Mul(decimal.NewFromInt(100)).Div(l.receita).StringFixed(2)
	}
	r := map[string]string{"loja": l.nome, "vendas": fmt.Sprint(l.vendas), "receita": l.receita.StringFixed(2), "ticket": razao(l.receita, l.vendas).StringFixed(2),
		"sobra": l.sobra.StringFixed(2), "margem": margem}
	if l.temEstoque {
		r["estoque"] = l.estoque.StringFixed(2)
	}
	if l.temInadimplente {
		r["inadimplencia"] = l.atraso.StringFixed(2)
	}
	if comparando {
		r["var_receita"], r["var_sobra"] = VariacaoPct(l.receita, l.receitaAnt), VariacaoPct(l.sobra, l.sobraAnt)
		r["receita_ant"], r["vendas_ant"], r["sobra_ant"] = l.receitaAnt.StringFixed(2), fmt.Sprint(l.vendasAnt), l.sobraAnt.StringFixed(2)
		r["ticket_ant"] = razao(l.receitaAnt, l.vendasAnt).StringFixed(2)
	}
	return r
}
