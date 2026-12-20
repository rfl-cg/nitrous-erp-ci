package mcpserver

import (
	"context"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/relatorios"
)

// GiroEstoqueIn são os filtros da ferramenta giro_estoque (LX-14c), os mesmos do relatório «giro-estoque».
type GiroEstoqueIn struct {
	LojaID       string `json:"loja_id,omitempty" jsonschema:"id da loja ou \"todas\" (padrão: todas as lojas do usuário)"`
	DiasParado   int    `json:"dias_parado,omitempty" jsonschema:"dias sem venda para o item contar como parado (padrão 90)"`
	DiasRuptura  int    `json:"dias_ruptura,omitempty" jsonschema:"janela, em dias, da venda que caracteriza a ruptura (padrão 30)"`
	Situacao     string `json:"situacao,omitempty" jsonschema:"parado, ruptura ou em_giro (padrão: todas)"`
	De           string `json:"de,omitempty" jsonschema:"início do período do giro, AAAA-MM-DD (padrão: 90 dias atrás)"`
	Ate          string `json:"ate,omitempty" jsonschema:"fim do período do giro, AAAA-MM-DD (padrão: hoje)"`
	GrupoID      string `json:"grupo_id,omitempty" jsonschema:"id da categoria (inclui as subcategorias)"`
	Marca        string `json:"marca,omitempty" jsonschema:"trecho da marca"`
	FornecedorID string `json:"fornecedor_id,omitempty" jsonschema:"id do fornecedor"`
	Ordenar      string `json:"ordenar,omitempty" jsonschema:"coluna: dias_sem_venda (padrão), capital (só com custos), saldo, giro, cobertura, vendido, ultima_venda, nome"`
	Ordem        string `json:"ordem,omitempty" jsonschema:"asc ou desc"`
	Pagina       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPag       int    `json:"por_pagina,omitempty" jsonschema:"linhas por página (padrão 25, máximo 500)"`
}

func addGiroEstoque(b *builder, d Deps) {
	b.em(acesso.IAEstoque)
	def(b, &mcp.Tool{Name: "giro_estoque", Description: "Giro do estoque (parado, giro, cobertura e ruptura) por item e loja: saldo, última venda, dias sem venda, giro, cobertura em dias, ruptura e, com a permissão de custos, custo médio, capital parado e a curva A/B/C do capital. Mesmo relatório «giro-estoque» de gerar_relatorio; a lista simples de itens sem venda é o «estoque-parado».", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in GiroEstoqueIn) (relatorios.RelatorioResultado, error) {
			f := map[string]string{"loja_id": in.LojaID, "situacao": in.Situacao, "de": in.De, "ate": in.Ate, "grupo_id": in.GrupoID, "marca": in.Marca, "fornecedor_id": in.FornecedorID}
			if in.DiasParado != 0 {
				f["dias_parado"] = strconv.Itoa(in.DiasParado)
			}
			if in.DiasRuptura != 0 {
				f["dias_ruptura"] = strconv.Itoa(in.DiasRuptura)
			}
			return d.Relatorios.Gerar(ctx, relatorios.RelatorioGiroEstoqueID, relatorios.Pedido{Filtros: f, Sort: in.Ordenar, Order: in.Ordem, Page: in.Pagina, PerPage: in.PorPag})
		})
}
