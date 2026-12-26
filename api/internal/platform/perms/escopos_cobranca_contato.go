package perms

// MCP-38: registrar_contato_cobranca anota numa conta a receber que uma pessoa já ligou ou mandou mensagem (escrita leve, sem envio).
// financeiro.receber.editar também altera valor, vencimento e cliente da conta, então NÃO entra no escopo mcp:write: o escopo da chave
// vale também nas rotas HTTP. financeiro.receber.cobrar só anota o contato, e o service de cobrança aceita as duas. Arquivo próprio
// para não colidir com a linha de Escopos de perms.go (mesmo molde de config.webhooks.ver).
func init() {
	for i := range Catalogo {
		if Catalogo[i].Modulo == "Financeiro" {
			Catalogo[i].Itens = append(Catalogo[i].Itens,
				Permissao{Chave: "financeiro.receber.cobrar", Nome: "Anotar contatos de cobrança numa conta a receber (ligou, mandou mensagem), sem editar a conta (agentes MCP gravam por aqui)"},
			)
		}
	}
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "financeiro.receber.cobrar")
}
