package perms

// MCP-31: leitura do fechamento de período e da configuração de e-mails pelo agente (consultar_fechamento_periodo e
// obter_config_emails). As permissões de gravar (config.fechamento, config.fechamento.excecao e config.email) NÃO entram no escopo
// mcp:read: o escopo da chave vale também nas rotas HTTP, e com elas a chave definiria o fechamento ou trocaria o SMTP.
// Estas duas só leem; os services de leitura aceitam a permissão de gravar OU a de ver. Arquivo próprio para não colidir com a
// linha de Escopos de perms.go (mesmo molde de config.canais.ver).
func init() {
	for i := range Catalogo {
		if Catalogo[i].Modulo == "Configurações" {
			Catalogo[i].Itens = append(Catalogo[i].Itens,
				Permissao{Chave: "config.fechamento.ver", Nome: "Ver até quando cada área está fechada e as exceções abertas (consulta feita por agentes MCP)"},
				Permissao{Chave: "config.email.ver", Nome: "Ver o servidor de envio dos e-mails da empresa, sem a senha (consulta feita por agentes MCP)"},
			)
		}
	}
	Escopos["mcp:read"] = append(Escopos["mcp:read"], "config.fechamento.ver", "config.email.ver")
}
