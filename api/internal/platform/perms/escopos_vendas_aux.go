package perms

// MCP-04: o escopo mcp:write ganha as permissões das opções auxiliares de Vendas (situações, canais, formas, mensagens, motivos de
// perda, configurações e numeração); MCP-02 e MCP-03 já deram as de Cadastros, Itens e Estoque. O agente nunca passa do que a
// pessoa por trás da chave pode. Campo extra de lançamento (financeiro.auxiliares.*) fica para o MCP-05.
// Fica em arquivo próprio para não colidir com a linha de Escopos de perms.go.
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "vendas.auxiliares.criar", "vendas.auxiliares.editar", "vendas.auxiliares.excluir")
}
