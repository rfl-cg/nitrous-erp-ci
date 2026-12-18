package perms

// MCP-05: o escopo mcp:write ganha as permissões das opções auxiliares do Financeiro (plano de contas, DRE, contas bancárias, situações,
// formas, rateio, modelos, configurações e numeração) e o que as contas fixas e as transferências entre contas exigem: editar e excluir
// contas a pagar (contas fixas) e excluir contas a receber (desfazer transferência). O agente nunca passa do que a pessoa por trás da
// chave pode. Arquivo próprio para não colidir com a linha de Escopos de perms.go.
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "financeiro.auxiliares.criar", "financeiro.auxiliares.editar", "financeiro.auxiliares.excluir",
		"financeiro.pagar.editar", "financeiro.pagar.excluir", "financeiro.receber.excluir")
}
