package movimento

// SaldoLojaSQL devolve a expressão SQL do saldo atual de um item (expressão de uuid) numa loja (expressão de uuid): o
// `item_lojas.atual`, ou zero se o item não tem linha na loja. É a única fonte do saldo por loja que a venda mostra
// (ItemParaVenda) e que os alternativos (ALT-01) oferecem.
func SaldoLojaSQL(itemExpr, lojaExpr string) string {
	return `coalesce((SELECT sl.atual FROM item_lojas sl WHERE sl.item_id = ` + itemExpr + ` AND sl.loja_id = ` + lojaExpr + `), 0)`
}

// VencidoBloqueadoSQL devolve o saldo do item na loja preso em lotes vencidos antes de `hojeExpr` (data), só de produto que bloqueia a
// venda de vencido (ALT-01b): esse saldo existe, mas não pode ser vendido.
func VencidoBloqueadoSQL(itemExpr, lojaExpr, hojeExpr string) string {
	return `coalesce((SELECT sum(vll.atual) FROM item_lote_lojas vll JOIN item_lotes vl ON vl.id = vll.lote_id JOIN itens vi ON vi.id = vl.item_id
		WHERE vl.item_id = ` + itemExpr + ` AND vll.loja_id = ` + lojaExpr + ` AND vll.atual > 0 AND vl.validade < ` + hojeExpr + `::date
		AND vi.controla_lote AND vi.lote_vencido = 'bloquear'), 0)`
}
