package perms

// MOD-01: permissões próprias dos modelos de orçamento e de venda. Ficam num arquivo à parte para não mexer em perms.go
// e para a chave de API (mcp:write) ganhar só estas, não todas as opções auxiliares de Vendas.
func init() {
	for i := range Catalogo {
		if Catalogo[i].Modulo == "Vendas" {
			Catalogo[i].Itens = append(Catalogo[i].Itens, acoes("vendas.modelos", "modelos de orçamento e de venda")[1:]...)
		}
	}
	Escopos["mcp:write"] = append(Escopos["mcp:write"], "vendas.modelos.criar", "vendas.modelos.editar", "vendas.modelos.excluir")
}
