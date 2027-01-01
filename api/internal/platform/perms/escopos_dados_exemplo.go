package perms

// DEMO-01: dados de exemplo. config.dados_exemplo carrega os dados de exemplo (a remoção só vale na tela: apagar cadastros fica fora
// do escopo do agente, que também não tem cadastros.*.excluir); config.dados_exemplo.ver só lê a contagem (agentes MCP leem por aqui).
// Quem tem config.empresa também pode usar as duas ações, como no «Configurar o Nitrous». Arquivo próprio para não colidir com a
// linha de Escopos de perms.go (mesmo molde de config.fechamento.ver).
func init() {
	for i := range Catalogo {
		if Catalogo[i].Modulo == "Configurações" {
			Catalogo[i].Itens = append(Catalogo[i].Itens,
				Permissao{Chave: "config.dados_exemplo", Nome: "Carregar e remover os dados de exemplo (clientes, produtos, vendas e contas fictícias para conhecer o sistema)"},
				Permissao{Chave: "config.dados_exemplo.ver", Nome: "Ver quantos dados de exemplo a empresa tem (consulta feita por agentes MCP)"},
			)
		}
	}
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "config.dados_exemplo")
	Escopos["mcp:read"] = append(Escopos["mcp:read"], "config.dados_exemplo.ver")
}
