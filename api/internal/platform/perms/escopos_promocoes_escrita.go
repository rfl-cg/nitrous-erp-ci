package perms

// MCP-42: salvar_cupom, salvar_promocao, excluir_cupom e excluir_promocao exigem itens.promocoes.criar, .editar e .excluir, que nenhum
// escopo MCP levava (só itens.promocoes.ver, em mcp:read). Sem elas a chave de API seria recusada pelo service, que é o mesmo das rotas
// HTTP. O agente continua limitado ao que a pessoa por trás da chave pode (iam.permissoesDoEscopo) e a escrita passa pela fila de
// aprovação do MCP (P-01b). Arquivo próprio para não colidir com a linha de Escopos de perms.go (mesmo molde de escopos_cobranca_contato.go).
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "itens.promocoes.criar", "itens.promocoes.editar", "itens.promocoes.excluir")
}
