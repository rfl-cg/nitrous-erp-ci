package perms

// MCP-61: boletos pelo agente. Emitir (emitir_boleto_<banco>), cancelar, protestar e conferir a emissão pela API, gerar a remessa e aplicar ou descartar o retorno do
// banco conferem, no service, permissões que nenhum escopo MCP levava (financeiro.boletos.criar, editar, exportar e importar). Sem elas a chave de API nunca teria a
// permissão que o service confere (a mesma das rotas HTTP) e o pedido não abriria (QUAL-52). Todas essas ferramentas só rodam depois da aprovação de uma pessoa na fila
// do MCP (exigeAprovacao + soPelaAprovacao), mesmo com a classe em «liberar»; o agente continua limitado ao que a pessoa por trás da chave pode
// (iam.permissoesDoEscopo). Arquivo próprio para não colidir com a linha de Escopos de perms.go (mesmo molde de escopos_vendas_aprovacao.go).
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "financeiro.boletos.criar", "financeiro.boletos.editar", "financeiro.boletos.exportar", "financeiro.boletos.importar")
}
