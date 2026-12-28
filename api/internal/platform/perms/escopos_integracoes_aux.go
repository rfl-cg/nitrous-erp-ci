package perms

// MCP-07b: o escopo mcp:write ganha precos.concorrentes.editar (atualizar_concorrente, ligar_produto_concorrente); criar já estava.
// Atenção: o escopo vale para a chave de API inteira, também nas rotas HTTP, então a chave com mcp:write passa a poder editar
// concorrentes e ligações também por HTTP. Ficam de fora de propósito: precos.concorrentes.excluir (apagar envio e os preços que ele
// gravou), precos.concorrentes.config (teto de gasto de IA) e integracoes.configurar (trocar credenciais e desconectar). Arquivo
// próprio para não colidir com a linha de Escopos de perms.go.
func init() {
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "precos.concorrentes.editar")
}
