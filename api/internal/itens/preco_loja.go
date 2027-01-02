package itens

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/db"
)

// Preço do item na loja (gestaoclick-63). A loja com tabela própria (TabelaPropriaSQL) vende pelo preço dela quando o item tem preço
// ali; sem preço, segue a tabela padrão. Loja sem tabela própria: as consultas ficam exatamente como eram.

// PrecoPadraoDaPropriaSQL é o preço do item na tabela padrão, só quando `tabela` é a própria de uma loja (NULL nas demais).
func PrecoPadraoDaPropriaSQL(item, tabela string) string {
	return `(SELECT dp.valor FROM item_precos dp JOIN tabelas_preco dt ON dt.id = dp.tabela_id AND dt.padrao AND dt.ativo
		WHERE dp.item_id = ` + item + ` AND EXISTS (SELECT 1 FROM tabelas_preco op WHERE op.id = ` + tabela + ` AND ` + TabelaPropriaSQL("op") + `))`
}

// PrecoNaTabelaSQL é o preço do item na tabela; sem preço nela, a própria de uma loja segue a padrão.
func PrecoNaTabelaSQL(item, tabela string) string {
	return `coalesce((SELECT tp.valor FROM item_precos tp WHERE tp.item_id = ` + item + ` AND tp.tabela_id = ` + tabela + `), ` + PrecoPadraoDaPropriaSQL(item, tabela) + `)`
}

// PrecoNaLojaSQL aplica a regra a uma consulta que já mostrava um preço (`atual`, sobre o item de apelido `item`). `propria` vem de
// TabelaPropriaTx: sem ela, `atual` e os argumentos voltam intactos.
func PrecoNaLojaSQL(propria *uuid.UUID, item, atual string, args []any) (string, []any) {
	if propria == nil {
		return atual, args
	}
	c := db.NovasCondicoes().ComArgs(slices.Clip(args)...)
	p := c.Param(*propria)
	return `coalesce(` + PrecoNaTabelaSQL(item, p+"::uuid") + `, ` + atual + `)`, c.Args
}

// PrecoDaCaixaTx é o preço da unidade de onde parte a linha por embalagem, na gravação e na simulação: o da tabela escolhida; sem
// escolha, o da tabela própria da loja quando o item tem preço, senão o da padrão. A linha por unidade chega ao mesmo preço pelas
// regras (a própria tem uma regra geral), e a embalagem não passa por elas.
func PrecoDaCaixaTx(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID, tabela *uuid.UUID) (decimal.Decimal, *uuid.UUID, bool, error) {
	if tabela == nil {
		propria, err := TabelaPropriaTx(ctx, tx, loja)
		if err != nil {
			return decimal.Zero, nil, false, err
		}
		if propria != nil {
			v, tab, achou, err := PrecoNaTabela(ctx, tx, item, propria)
			if err != nil || achou {
				return v, tab, achou, err
			}
		}
	}
	return PrecoNaTabela(ctx, tx, item, tabela)
}
