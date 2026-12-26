package perms

// MCP-57: Vendas e orçamentos por operação. As ferramentas que apagam documento (excluir_pedidos, agrupar_orcamentos, agrupar_vendas), mandam mensagem ao
// cliente, emitem ou cancelam vale-compra e mexem nas metas de venda conferem, no service, permissões que nenhum escopo MCP levava (excluir de orçamentos e
// de vendas, criar e cancelar vale, editar metas). Sem elas a chave de API nunca teria a permissão que o service confere (a mesma das rotas HTTP) e o pedido
// não abriria. Todas essas ferramentas só rodam depois da aprovação de uma pessoa na fila do MCP (exigeAprovacao + soPelaAprovacao), mesmo com a classe em
// «liberar»; o agente continua limitado ao que a pessoa por trás da chave pode (iam.permissoesDoEscopo). Desfazer o fechamento de comissões pede também
// financeiro.pagar.editar, que fica fora do escopo de propósito (editar contas a pagar não é do agente): ela não entra aqui (ver PENDENCIAS.md).
// Arquivo próprio para não colidir com a linha de Escopos de perms.go (mesmo molde de escopos_itens_excluir.go).
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "vendas.orcamentos.excluir", "vendas.vendas.excluir", "vendas.vales.criar", "vendas.vales.editar", "vendas.metas.editar")
}
