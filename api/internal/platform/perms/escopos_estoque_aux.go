package perms

// MCP-03: o escopo mcp:write ganha as permissões das opções auxiliares de Estoque e da exclusão de compras, que as ferramentas
// salvar_situacao_compra, salvar_centro_custo, salvar_config_estoque, excluir_compras etc. exigem (o agente nunca passa do que a
// pessoa por trás da chave pode). Fica em arquivo próprio para não colidir com a linha de Escopos de perms.go.
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "estoque.auxiliares.criar", "estoque.auxiliares.editar", "estoque.auxiliares.excluir", "estoque.compras.excluir")
}
