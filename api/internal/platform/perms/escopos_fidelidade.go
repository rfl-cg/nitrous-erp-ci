package perms

// FID-01: o resgate de pontos em vale-compra (resgatar_pontos_fidelidade) é dinheiro a favor do cliente: o agente só pede e o vale nasce quando uma
// pessoa aprova o pedido na fila do MCP (exigeAprovacao + soPelaAprovacao), como criar_vale_compra. Para o pedido abrir, a chave precisa da permissão que o
// service confere. Ligar e ajustar o programa (marketing.fidelidade.editar) continua só pela tela. Arquivo próprio para não colidir com a linha de Escopos de perms.go.
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "marketing.fidelidade.resgatar")
}
