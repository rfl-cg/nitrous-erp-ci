package relatorios

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/vendas"
)

// EST-07: Idade do estoque e Estoque parado. Os dois leem o saldo atual (item_lojas.atual), sem reconstruir a posição de uma data
// (isso é do EST-05), e o custo vigente da loja (custoLoja, o mesmo da posição de estoque). Cada linha é um produto (ou variação)
// numa loja. A idade vem da última ENTRADA no razão estoque_movimentos; o parado, da última VENDA efetivada em pedido_itens.
//
// Origens que zeram a idade: compra, transferência recebida, saldo inicial, cadastro e migração. Ajuste e contagem positivos,
// devolução e estorno de venda não «rejuvenescem» o estoque (a mercadoria já era da loja ou é correção de saldo).
// O sentido do movimento é o do razão (tipo = 'entrada' soma; 'saida' subtrai).

const (
	RelatorioIdadeEstoqueID  = "idade-estoque"
	RelatorioEstoqueParadoID = "estoque-parado"
	ParadoDiasPadrao         = 90
	origensEntradaEstoque    = `('compra','transferencia','saldo_inicial','cadastro','migracao')`
	faixaSemEntrada          = "Sem entrada"
)

// faixaIdadeSQL põe os dias desde a última entrada na faixa: 0–30, 31–60, 61–90, 91–180 e mais de 180.
const faixaIdadeSQL = `CASE WHEN dias IS NULL THEN '` + faixaSemEntrada + `' WHEN dias <= 30 THEN '0 a 30 dias' WHEN dias <= 60 THEN '31 a 60 dias'
 WHEN dias <= 90 THEN '61 a 90 dias' WHEN dias <= 180 THEN '91 a 180 dias' ELSE 'Mais de 180 dias' END`

var faixasIdade = []string{"0 a 30 dias", "31 a 60 dias", "61 a 90 dias", "91 a 180 dias", "Mais de 180 dias", faixaSemEntrada}

// PermsSaldoVenda são as permissões dos relatórios que cruzam o saldo com as vendas (Estoque parado e Giro do estoque).
var PermsSaldoVenda = []string{"relatorios.estoque.ver", "itens.produtos.ver", "vendas.vendas.ver"}

// condItemSaldoSQL escolhe os itens com saldo por loja (alias x = itens; a variação conta, o pai só agrupa).
const condItemSaldoSQL = `x.tipo='produto' AND x.movimenta_estoque AND x.deleted_at IS NULL AND NOT x.possui_variacoes`

// condVendaEfetivadaSQL escolhe as vendas que contam como venda (aliases p = pedidos e sp = situacoes_pedido): a mesma regra da
// Sobra por pedido. Serve à última venda do Estoque parado e às quantidades do Giro do estoque.
const condVendaEfetivadaSQL = `p.deleted_at IS NULL AND ` + vendas.CondicaoEtapaVendaSQL + ` AND sp.lanca_financeiro`

// lateralUltimaEntradaSQL traz a data da última ENTRADA do item na loja (alias il = item_lojas): a idade do estoque e o ponto de
// partida do «parado» de quem nunca vendeu. Coluna: ultima_entrada.
const lateralUltimaEntradaSQL = ` LEFT JOIN LATERAL (SELECT (max(m.created_at) AT TIME ZONE 'America/Sao_Paulo')::date ultima_entrada FROM estoque_movimentos m
  WHERE m.item_id = il.item_id AND m.loja_id = il.loja_id AND m.tipo = 'entrada' AND m.origem IN ` + origensEntradaEstoque + `) en ON true`

var filtrosSaldoEstoque = []filtroDef{{"grupo_id", "Grupo", TipoTexto, nil}, {"fornecedor_id", "Fornecedor", TipoTexto, nil}, {"marca", "Marca", TipoTexto, nil}}

func idadeEstoque() *Def {
	return &Def{Perms: []string{"relatorios.estoque.ver", "itens.produtos.ver"}, AceitaLoja: true, LojaPadrao: "todas", Run: rodarIdadeEstoque, ColunaProduto: "produto", ChaveProduto: "_item",
		Info: RelatorioInfo{ID: RelatorioIdadeEstoqueID, Grupo: GrupoEstoque, Titulo: "Idade do estoque", Descricao: "Saldo de cada produto e loja com os dias desde a última entrada, em faixas de idade. Produto sem entrada registrada aparece na faixa «Sem entrada». Estoque migrado conta a partir da data da migração.",
			OrdemPadrao: "dias", OrdemDesc: true, AbreGerado: true, Filtros: filtrosDe(filtrosSaldoEstoque),
			Colunas: colunasDe([]colunaDef{
				{"codigo", "Cód. interno", TipoTexto, "codigo", true, false}, {"produto", "Produto", TipoTexto, "lower(produto)", true, false}, {"loja", "Loja", TipoTexto, "lower(loja)", true, false},
				{"saldo", "Saldo", TipoNumero, "saldo", true, false}, {"unidade", "Unidade", TipoTexto, "unidade", false, false},
				{"custo_unit", "Custo unit.", TipoDinheiro, "custo_unit", true, true}, {"valor", "Valor em estoque", TipoDinheiro, "valor", true, true},
				{"ultima_entrada", "Última entrada", TipoData, "ultima_entrada", true, false}, {"dias", "Dias", TipoNumero, "coalesce(dias,99999)", true, false}, {"faixa", "Faixa", TipoTexto, "coalesce(dias,99999)", true, false},
			})}}
}

func estoqueParado() *Def {
	return &Def{Perms: PermsSaldoVenda, AceitaLoja: true, LojaPadrao: "todas", Run: rodarEstoqueParado, ColunaProduto: "produto", ChaveProduto: "_item",
		Info: RelatorioInfo{ID: RelatorioEstoqueParadoID, Grupo: GrupoEstoque, Titulo: "Estoque parado", Descricao: "Produtos com saldo e sem venda há N dias ou mais (padrão 90), com o valor imobilizado. Produto nunca vendido conta desde a última entrada.",
			OrdemPadrao: "dias", OrdemDesc: true, AbreGerado: true, Filtros: filtrosDe(append([]filtroDef{{"dias_parado", "Sem vender há (dias)", TipoTexto, nil}}, filtrosSaldoEstoque...)),
			Colunas: colunasDe([]colunaDef{
				{"codigo", "Cód. interno", TipoTexto, "codigo", true, false}, {"produto", "Produto", TipoTexto, "lower(produto)", true, false}, {"loja", "Loja", TipoTexto, "lower(loja)", true, false},
				{"saldo", "Saldo", TipoNumero, "saldo", true, false}, {"unidade", "Unidade", TipoTexto, "unidade", false, false},
				{"custo_unit", "Custo unit.", TipoDinheiro, "custo_unit", true, true}, {"valor", "Valor imobilizado", TipoDinheiro, "valor", true, true},
				{"ultima_venda", "Última venda", TipoData, "ultima_venda", true, false}, {"ultima_entrada", "Última entrada", TipoData, "ultima_entrada", false, false},
				{"dias", "Dias sem vender", TipoNumero, "coalesce(dias,99999)", true, false},
			})}}
}

// filtrosSaldoItens acrescenta a b as lojas permitidas e os filtros de grupo (com as subcategorias), fornecedor e marca, que valem
// para o pai da variação (aliases il = item_lojas, x = itens, pa = pai). Os ids são conferidos com a empresa.
func filtrosSaldoItens(ctx context.Context, tx pgx.Tx, c Consulta, b *db.Condicoes) error {
	if c.LojasFiltrar {
		b.Add("il.loja_id = ANY(?::uuid[])", c.Lojas)
	}
	for _, id := range []string{"grupo_id", "fornecedor_id"} {
		v := c.F[id]
		if v == "" {
			continue
		}
		u, err := idFiltro(id, v)
		if err != nil {
			return err
		}
		if err := confere(ctx, tx, u, id); err != nil {
			return err
		}
		if id == "grupo_id" {
			b.Add("(coalesce(pa.grupo_id,x.grupo_id) = ? OR coalesce(pa.grupo_id,x.grupo_id) IN (SELECT id FROM grupos_produtos WHERE pai_id = ?))", u)
		} else {
			b.Add("EXISTS (SELECT 1 FROM item_fornecedores fo WHERE fo.item_id = coalesce(x.pai_id,x.id) AND fo.fornecedor_id = ?)", u)
		}
	}
	if v := c.F["marca"]; v != "" {
		b.Add("coalesce(pa.campos_extras,x.campos_extras)->>'marca' ILIKE ?", db.Contem(v))
	}
	return nil
}

// saldosBase monta o CTE `s` com um saldo positivo por produto e loja (variação por variação; o pai só agrupa), nas lojas
// permitidas e nos filtros de grupo, fornecedor e marca (os do pai). $1 é a data de hoje (Brasília).
func saldosBase(ctx context.Context, tx pgx.Tx, c Consulta, comVenda bool) (string, []any, error) {
	b := db.NovasCondicoes().ComArgs(br.Hoje())
	b.Raw(condItemSaldoSQL + ` AND il.atual > 0`)
	if err := filtrosSaldoItens(ctx, tx, c, b); err != nil {
		return "", nil, err
	}
	venda, lateralVenda := "", ""
	if comVenda {
		venda = `, ve.ultima_venda`
		lateralVenda = ` LEFT JOIN LATERAL (SELECT max(p.data_venda) ultima_venda FROM pedido_itens pit JOIN pedidos p ON p.id = pit.pedido_id JOIN situacoes_pedido sp ON sp.id = p.situacao_venda_id
 WHERE pit.item_id = il.item_id AND p.loja_id = il.loja_id AND ` + condVendaEfetivadaSQL + ` AND p.data_venda <= $1::date) ve ON true`
	}
	sql := `WITH s AS MATERIALIZED (SELECT x.id item_id, il.loja_id, x.codigo, CASE WHEN pa.id IS NULL THEN x.nome ELSE pa.nome || ' · ' || coalesce(x.variacao,'') END produto, lj.nome loja,
 il.atual saldo, coalesce(u.sigla,'') unidade, ` + custoLoja + ` custo_unit, en.ultima_entrada` + venda + `
 FROM item_lojas il JOIN itens x ON x.id = il.item_id LEFT JOIN itens pa ON pa.id = x.pai_id JOIN lojas lj ON lj.id = il.loja_id
 LEFT JOIN unidades u ON u.id = coalesce(x.unidade_id, pa.unidade_id)
` + lateralUltimaEntradaSQL + lateralVenda + `
 WHERE ` + strings.Join(b.Onde, " AND ") + `) `
	return sql, b.Args, nil
}

func rodarIdadeEstoque(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	s, args, err := saldosBase(ctx, tx, c, false)
	if err != nil {
		return out, err
	}
	base := s + `, r AS (SELECT s.*, round(saldo * custo_unit, 2) valor, ($1::date - ultima_entrada) dias FROM s), f AS (SELECT r.*, ` + faixaIdadeSQL + ` faixa FROM r) `
	rows, err := tx.Query(ctx, base+`SELECT faixa, count(*)::int, coalesce(sum(valor),0) FROM f GROUP BY faixa`, args...)
	if err != nil {
		return out, err
	}
	nFaixa, vFaixa := map[string]int{}, map[string]decimal.Decimal{}
	var total decimal.Decimal
	for rows.Next() {
		var f string
		var n int
		var v decimal.Decimal
		if err := rows.Scan(&f, &n, &v); err != nil {
			rows.Close()
			return out, err
		}
		nFaixa[f], vFaixa[f] = n, v
		total = total.Add(v)
		out.Total += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	out.Cartoes = []RelatorioCartao{{Rotulo: "Itens em estoque", Valor: fmt.Sprint(out.Total), Tipo: "numero", Detalhe: "produtos e lojas com saldo"}}
	if c.VerCustos {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Valor em estoque", Valor: total.StringFixed(2), Tipo: "dinheiro", Detalhe: "ao custo", Custo: true})
	}
	for _, f := range faixasIdade {
		cart := RelatorioCartao{Rotulo: f, Valor: fmt.Sprint(nFaixa[f]), Tipo: "numero", Detalhe: "itens"}
		if c.VerCustos {
			cart.Detalhe = "itens · R$ " + br.Moeda(vFaixa[f].StringFixed(2))
		}
		out.Cartoes = append(out.Cartoes, cart)
	}
	sql := base + fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT item_id _item, codigo, produto, loja, trim_scale(saldo) saldo, unidade, round(custo_unit,2) custo_unit, valor, ultima_entrada::text ultima_entrada, dias, faixa
 FROM f ORDER BY %s %s NULLS LAST, produto, loja, item_id%s) r`, c.OrdemSQL, c.Direcao(), c.SQLJanela())
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, sql, args)
	return out, err
}

func rodarEstoqueParado(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	dias, err := inteiroInativos(c.F, "dias_parado", ParadoDiasPadrao, 1, 3650)
	if err != nil {
		return out, err
	}
	s, args, err := saldosBase(ctx, tx, c, true)
	if err != nil {
		return out, err
	}
	pa := db.NovasCondicoes().ComArgs(args...)
	diasParam := pa.Param(dias)
	args = pa.Args
	// sem venda, vale a última entrada (produto recém-chegado ainda não é parado); sem nenhuma das duas, é parado
	base := s + `, r AS (SELECT s.*, round(saldo * custo_unit, 2) valor, ($1::date - coalesce(ultima_venda, ultima_entrada)) dias FROM s),
 f AS (SELECT * FROM r WHERE dias IS NULL OR dias >= ` + diasParam + `::int) `
	var valor decimal.Decimal
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int, coalesce(sum(valor),0) FROM f`, args...).Scan(&out.Total, &valor); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	out.Cartoes = []RelatorioCartao{{Rotulo: "Itens sem giro", Valor: fmt.Sprint(out.Total), Tipo: "numero", Detalhe: detalheEstoqueParado(dias)}}
	if c.VerCustos {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Valor imobilizado", Valor: valor.StringFixed(2), Tipo: "dinheiro", Detalhe: "ao custo", Custo: true})
	}
	sql := base + fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT item_id _item, codigo, produto, loja, trim_scale(saldo) saldo, unidade, round(custo_unit,2) custo_unit, valor, ultima_venda::text ultima_venda,
 ultima_entrada::text ultima_entrada, dias FROM f ORDER BY %s %s NULLS LAST, produto, loja, item_id%s) r`, c.OrdemSQL, c.Direcao(), c.SQLJanela())
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, sql, args)
	return out, err
}
