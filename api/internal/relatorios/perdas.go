package relatorios

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// OE-09: perdas de estoque por motivo, produto e loja. Lê os movimentos de origem "perda" (saídas por quebra, vencimento,
// furto, amostra ou uso interno) ao custo do produto na hora. O custo só aparece para quem tem relatorios.custos.ver.
func perdasEstoque() *Def {
	return &Def{Perms: []string{"relatorios.estoque.ver", "estoque.ajustes.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarPerdas, ColunaProduto: "produto", ChaveProduto: "_item",
		Info: RelatorioInfo{ID: "perdas-estoque", Grupo: GrupoEstoque, Titulo: "Perdas de estoque", Descricao: "Saídas por perda ou descarte no período, com o motivo, o produto, a loja e o custo.",
			OrdemPadrao: "data", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{{"de", "Período de", TipoData, nil}, {"ate", "Período até", TipoData, nil}, {"motivo_perda_estoque_id", "Motivo da perda", TipoTexto, nil}, {"item_id", "Produto", TipoTexto, nil}}),
			Colunas: colunasDe([]colunaDef{
				{"data", "Data", TipoData, "data", true, false}, {"numero", "Ajuste", TipoNumero, "numero", true, false}, {"motivo", "Motivo", TipoTexto, "lower(motivo)", true, false},
				{"produto", "Produto", TipoTexto, "lower(produto)", true, false}, {"quantidade", "Quantidade", TipoNumero, "quantidade", true, false}, {"unidade", "Unidade", TipoTexto, "unidade", false, false},
				{"loja", "Loja", TipoTexto, "loja", true, false}, {"custo_unit", "Custo unit.", TipoDinheiro, "custo_unit", true, true}, {"custo_total", "Custo total", TipoDinheiro, "custo_total", true, true},
			})}}
}

func rodarPerdas(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b := &db.Condicoes{}
	b.Raw("m.origem = 'perda'")
	if c.LojasFiltrar {
		b.Add("m.loja_id = ANY(?::uuid[])", c.Lojas)
	}
	for _, f := range []struct{ id, col string }{{"motivo_perda_estoque_id", "a.motivo_id"}, {"item_id", "m.item_id"}} {
		if v := c.F[f.id]; v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return out, apperr.InvalidMsg("Identificador inválido.")
			}
			if err := confere(ctx, tx, id, f.id); err != nil {
				return out, err
			}
			b.Add(f.col+"=?", v)
		}
	}
	b.AddPeriodoDia("m.created_at", c.F["de"], c.F["ate"])
	base := `WITH r AS (SELECT m.id, (m.created_at AT TIME ZONE 'America/Sao_Paulo')::date::text data, a.numero, coalesce(mo.nome, '') motivo, m.item_id _item, i.nome produto, m.quantidade, coalesce(u.sigla, '') unidade,
		l.nome loja, m.custo_unit, round(m.quantidade * m.custo_unit, 2) custo_total
		FROM estoque_movimentos m JOIN estoque_ajustes a ON a.id = m.origem_id JOIN itens i ON i.id = m.item_id JOIN lojas l ON l.id = m.loja_id
		LEFT JOIN unidades u ON u.id = i.unidade_id LEFT JOIN motivos_perda_estoque mo ON mo.id = a.motivo_id WHERE ` + joinE(b.Onde) + `) `
	var qtd, custo string
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int, coalesce(sum(quantidade), 0)::text, coalesce(sum(custo_total), 0)::text FROM r`, b.Args...).Scan(&out.Total, &qtd, &custo); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	out.Cartoes = []RelatorioCartao{{Rotulo: "Perdas", Valor: fmt.Sprint(out.Total), Tipo: "numero", Detalhe: "linhas no período"}, {Rotulo: "Custo das perdas", Valor: custo, Tipo: "dinheiro", Custo: true}}
	dir := c.Direcao()
	var err error
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(r) FROM r ORDER BY %s %s,id%s", c.OrdemSQL, dir, c.SQLJanela()), b.Args)
	return out, err
}

func joinE(ws []string) string {
	s := ""
	for i, w := range ws {
		if i > 0 {
			s += " AND "
		}
		s += w
	}
	return s
}
