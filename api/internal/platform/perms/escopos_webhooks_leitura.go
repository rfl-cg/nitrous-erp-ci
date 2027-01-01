package perms

// MCP-37: leitura dos webhooks pelo agente (obter_webhook, tipos_evento_webhook, obter_entrega_webhook, mais as duas listas que já
// existiam). config.webhooks também cadastra, gira o segredo, testa, reenvia e exclui, então NÃO entra no escopo mcp:read: o escopo da
// chave vale também nas rotas HTTP. config.webhooks.ver só lê (o segredo nunca sai em nenhuma resposta) e os services de leitura aceitam
// as duas. Arquivo próprio para não colidir com a linha de Escopos de perms.go (mesmo molde de config.canais.ver).
func init() {
	for i := range Catalogo {
		if Catalogo[i].Modulo == "Configurações" {
			Catalogo[i].Itens = append(Catalogo[i].Itens,
				Permissao{Chave: "config.webhooks.ver", Nome: "Ver os webhooks de saída, os eventos assináveis e o histórico de entregas, sem o segredo (consulta feita por agentes MCP)"},
			)
		}
	}
	Escopos["mcp:read"] = append(Escopos["mcp:read"], "config.webhooks.ver")
}
