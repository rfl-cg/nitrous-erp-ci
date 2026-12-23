package movimento

import "nitrous/api/internal/estoque/lotesql"

// SaldoLojaSQL devolve a expressão SQL do saldo atual de um item (expressão de uuid) numa loja (expressão de uuid): o
// `item_lojas.atual`, ou zero se o item não tem linha na loja. É a única fonte do saldo por loja que a venda mostra
// (ItemParaVenda) e que os alternativos (ALT-01) oferecem.
func SaldoLojaSQL(itemExpr, lojaExpr string) string {
	return `coalesce((SELECT sl.atual FROM item_lojas sl WHERE sl.item_id = ` + itemExpr + ` AND sl.loja_id = ` + lojaExpr + `), 0)`
}

// VencidoBloqueadoSQL devolve o saldo do item na loja preso em lotes vencidos antes de `hojeExpr` (data), só de produto que bloqueia a
// venda de vencido (ALT-01b): esse saldo existe, mas não pode ser vendido.
func VencidoBloqueadoSQL(itemExpr, lojaExpr, hojeExpr string) string {
	return `coalesce((SELECT sum(v.saldo) FROM (` + lotesql.Bloqueavel + `) v
		WHERE v.item_id = ` + itemExpr + ` AND v.loja_id = ` + lojaExpr + ` AND v.validade < ` + hojeExpr + `::date), 0)`
}
