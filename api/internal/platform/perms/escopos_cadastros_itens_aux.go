package perms

// MCP-02: o escopo mcp:write ganha as permissões das opções auxiliares de Cadastros e de Itens, que as ferramentas salvar_tipo_contato,
// salvar_campo_extra, salvar_unidade, excluir_grades etc. exigem (o agente nunca passa do que a pessoa por trás da chave pode).
// Fica em arquivo próprio para não colidir com a linha de Escopos de perms.go.
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "cadastros.auxiliares.criar", "cadastros.auxiliares.editar", "cadastros.auxiliares.excluir", "itens.auxiliares.criar", "itens.auxiliares.editar", "itens.auxiliares.excluir")
}
