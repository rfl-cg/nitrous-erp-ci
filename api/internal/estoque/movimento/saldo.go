package movimento

// SaldoLojaSQL devolve a expressão SQL do saldo atual de um item (expressão de uuid) numa loja (expressão de uuid): o
// `item_lojas.atual`, ou zero se o item não tem linha na loja. É a única fonte do saldo por loja que a venda mostra
// (ItemParaVenda) e que os alternativos (ALT-01) oferecem.
func SaldoLojaSQL(itemExpr, lojaExpr string) string {
	return `coalesce((SELECT sl.atual FROM item_lojas sl WHERE sl.item_id = ` + itemExpr + ` AND sl.loja_id = ` + lojaExpr + `), 0)`
}
