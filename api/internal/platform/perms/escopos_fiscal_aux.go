package perms

// MCP-06: o escopo mcp:write ganha editar e excluir das opções auxiliares do Fiscal (grupos de tributação, naturezas de operação e
// configuração da NFS-e); criar já estava. O agente nunca passa do que a pessoa por trás da chave pode. Arquivo próprio para não
// colidir com a linha de Escopos de perms.go.
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "fiscal.auxiliares.editar", "fiscal.auxiliares.excluir")
}
