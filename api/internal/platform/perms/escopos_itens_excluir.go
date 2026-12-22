package perms

// MCP-56: excluir_produto e excluir_servico exigem itens.produtos.excluir e itens.servicos.excluir, que nenhum escopo MCP levava (só criar e editar). Sem
// elas a chave de API nunca teria a permissão que o service confere (o mesmo das rotas HTTP) e o pedido de exclusão não abriria. O agente continua
// limitado ao que a pessoa por trás da chave pode (iam.permissoesDoEscopo) e a exclusão só roda depois da aprovação de uma pessoa na fila do MCP
// (P-01b). Arquivo próprio para não colidir com a linha de Escopos de perms.go (mesmo molde de escopos_promocoes_escrita.go).
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "itens.produtos.excluir", "itens.servicos.excluir")
}
