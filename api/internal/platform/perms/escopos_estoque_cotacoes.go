package perms

// MCP-46: o escopo mcp:write ganha as permissões de editar e de excluir cotações, que as ferramentas atualizar_cotacao, enviar_cotacao e
// excluir_cotacoes exigem (criar cotação e criar compra já estavam no escopo). O agente nunca passa do que a pessoa por trás da chave pode
// (iam.permissoesDoEscopo). Atenção (como no MCP-07b): o escopo vale para a chave de API inteira, também nas rotas HTTP, então a chave com
// mcp:write passa a poder editar e excluir cotações também por HTTP (inclusive enviar o e-mail, que só pelo MCP espera a aprovação de uma
// pessoa, exigeAprovacao). Fica em arquivo próprio para não colidir com a linha de Escopos de perms.go.
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "estoque.cotacoes.editar", "estoque.cotacoes.excluir")
}
