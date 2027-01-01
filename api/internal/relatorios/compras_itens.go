package relatorios

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

func produtosComprados() *Def   { return itensComprados(false) }
func servicosContratados() *Def { return itensComprados(true) }

func itensComprados(servico bool) *Def {
	d := relatorioCompras()
	id, titulo, rotulo, filtro := "produtos-comprados", "Produtos comprados", "Produto", "item_id"
	if servico {
		id, titulo, rotulo, filtro = "servicos-contratados", "Serviços contratados", "Serviço", "servico_id"
	}
	// A referência não filtra por tipo, funcionário nem transportadora nestes relatórios.
	base := []RelatorioFiltro{}
	for _, f := range d.Info.Filtros {
		if f.ID != "tipo" && f.ID != "vendedor_id" && f.ID != "transportadora_id" {
			base = append(base, f)
		}
	}
	d.Info = RelatorioInfo{ID: id, Grupo: GrupoEstoque, Titulo: titulo, Descricao: "Quantidade, valor unitário médio e total por item no período.", OrdemPadrao: "quantidade", OrdemDesc: true, AbreGerado: true, Filtros: append(base, filtrosDe([]filtroDef{{filtro, rotulo, TipoTexto, nil}, {"grupo_id", "Grupo", TipoTexto, nil}})...), Colunas: valoresDeCompra(colunasDe([]colunaDef{
		{"codigo", "Código", TipoTexto, "codigo", true, false}, {"produto", rotulo, TipoTexto, "produto", true, false}, {"quantidade", "Quantidade", TipoNumero, "quantidade", true, false},
		{"valor_unit", "Valor unitário", TipoDinheiro, "valor_unit", true, false}, {"valor_total", "Valor total", TipoDinheiro, "valor_total", true, false}, {"custo_total", "Custo total", TipoDinheiro, "custo_total", false, true},
	}), "valor_unit", "valor_total")}
	d.Run = rodarItensComprados(servico)
	d.ColunaProduto, d.ChaveProduto = "produto", "_item"
	return d
}

// O rateio usa todas as linhas da compra antes dos filtros de item. A diferença
// de centavos fica na última linha, preservando exatamente o total do documento.
func rodarItensComprados(servico bool) Runner {
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		var out Saida
		b, err := filtrosCompra(ctx, tx, c)
		if err != nil {
			return out, err
		}
		compra := append([]string(nil), b.Onde...)
		// Fornecedor refere-se ao documento de compra, não ao cadastro do item.
		filtros := Consulta{F: map[string]string{}}
		for _, chave := range []string{"item_id", "servico_id", "grupo_id"} {
			filtros.F[chave] = c.F[chave]
		}
		if err = filtrosItem(ctx, tx, filtros, b); err != nil {
			return out, err
		}
		tipo := "produto"
		if servico {
			tipo = "servico"
		}
		b.Add("x.tipo=?", tipo)
		base := `WITH rateio AS (
 SELECT x.*,c.total,
 round((c.total-ps.s)*CASE WHEN ps.s<>0 THEN x.subtotal/ps.s ELSE 1::numeric/ps.n END,2) ajuste,
 row_number() OVER (PARTITION BY c.id ORDER BY x.ordem DESC) ultima
 FROM compra_itens x JOIN compras c ON c.id=x.compra_id AND ` + strings.Join(compra, " AND ") + `
 JOIN LATERAL(SELECT sum(y.subtotal) s,count(*) n FROM compra_itens y WHERE y.compra_id=c.id)ps ON true
 ), linhas AS (
 SELECT rateio.*,subtotal+ajuste+CASE WHEN ultima=1 THEN total-sum(subtotal+ajuste) OVER (PARTITION BY compra_id) ELSE 0 END custo
 FROM rateio
 ), g AS (
 SELECT i.id,i.codigo,i.nome produto,sum(x.quantidade) quantidade,sum(x.subtotal) valor_total,sum(x.custo) custo_total
 FROM linhas x JOIN compras c ON c.id=x.compra_id JOIN itens i ON i.id=x.item_id
 WHERE ` + strings.Join(b.Onde[len(compra):], " AND ") + ` GROUP BY i.id,i.codigo,i.nome
 ) `
		var qtd, valor, custo string
		err = tx.QueryRow(ctx, base+`SELECT count(*)::int,coalesce(sum(quantidade),0)::text,coalesce(sum(valor_total),0)::text,coalesce(sum(custo_total),0)::text FROM g`, b.Args...).Scan(&out.Total, &qtd, &valor, &custo)
		if err != nil {
			return out, err
		}
		if c.Exportar && out.Total > c.Limite {
			return out, nil
		}
		out.Cartoes = []RelatorioCartao{{Rotulo: "Valor total", Valor: valor, Tipo: "dinheiro", ValorCompra: true}, {Rotulo: "Custo total", Valor: custo, Tipo: "dinheiro", Custo: true}, {Rotulo: "Quantidade", Valor: qtd, Tipo: "numero"}}
		// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
		out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT id _item,codigo,produto,trim_scale(round(quantidade,3)) quantidade,round(valor_total/nullif(quantidade,0),2) valor_unit,round(valor_total,2) valor_total,round(custo_total,2) custo_total FROM g ORDER BY %s %s,produto,id%s)r`, c.OrdemSQL, c.Direcao(), c.SQLJanela()), b.Args)
		return out, err
	}
}
