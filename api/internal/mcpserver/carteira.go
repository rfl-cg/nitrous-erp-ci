package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/relatorios"
)

// colunasCarteira são as colunas que a carteira em risco ordena (as mesmas do enum de sort da rota HTTP).
var colunasCarteira = []string{"valor_em_risco", "cliente", "nivel", "ultima_compra", "dias", "ciclo", "ticket", "loja", "vendedor"}

type ClientesEmRiscoIn struct {
	VendedorID string `json:"vendedor_id,omitempty" jsonschema:"vendedor da carteira"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"loja da última compra, ou todas (padrão)"`
	Nivel      string `json:"nivel,omitempty" jsonschema:"atencao, risco ou perdido; vazio: os três"`
	OrdenarIn
	Pagina int `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	PorPag int `json:"por_pagina,omitempty" jsonschema:"itens por página (padrão 25, máximo 500)"`
}

type CarteiraClienteIn struct {
	ClienteID string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
}

func addCarteira(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "clientes_em_risco", Description: "Carteira em risco: clientes que pararam de comprar no ritmo deles. Para cada um, o ciclo típico (mediana dos intervalos das últimas 6 vendas), os dias sem comprar, o nível (atenção a partir de 1,5 vez o ciclo, risco a partir de 2 vezes, perdido a partir de 3 vezes ou de mais de 180 dias) e o valor em risco (ticket médio × compras esperadas e não feitas). Mesma conta do relatório carteira-em-risco. Ordenar por (ordenar): valor_em_risco (padrão), cliente, nivel, ultima_compra, dias, ciclo, ticket, loja ou vendedor.", Annotations: ro},
		func(ctx context.Context, in ClientesEmRiscoIn) (relatorios.CarteiraResultado, error) {
			if err := in.OrdenarIn.Validar(colunasCarteira...); err != nil {
				return relatorios.CarteiraResultado{}, err
			}
			desc := in.Ordem != "asc"
			if in.Ordenar != "" && in.Ordenar != "valor_em_risco" && in.Ordem == "" {
				desc = false
			}
			return d.Relatorios.CarteiraEmRisco(ctx, relatorios.FiltroCarteira{VendedorID: in.VendedorID, LojaID: in.LojaID, Nivel: in.Nivel, Sort: in.Ordenar, Desc: desc, Page: in.Pagina, PerPage: in.PorPag})
		})
	def(b, &mcp.Tool{Name: "carteira_do_cliente", Description: "Devolve o nível de risco de um cliente (o selo «em risco» da ficha): ciclo típico de compra, dias sem comprar, nível (atenção, risco ou perdido) e valor em risco. Nível vazio significa no ritmo ou sem histórico. Mesmo cálculo de clientes_em_risco, para um único cliente.", Annotations: ro},
		func(ctx context.Context, in CarteiraClienteIn) (relatorios.CarteiraItem, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return relatorios.CarteiraItem{}, err
			}
			return d.Relatorios.CarteiraDoCliente(ctx, id)
		})
	def(b, &mcp.Tool{Name: "rfm_do_cliente", Description: "Devolve as notas RFM (recência, frequência e valor, de 1 a 5) e o segmento de um cliente (o selo da ficha): Campeões, Fiéis, Promissores, Em risco, Hibernando ou Perdidos, calculado sobre todos os clientes das lojas do usuário nos últimos 12 meses. Segmento vazio: sem compras no período. Exige as permissões do relatório «Clientes por RFM» (relatorios.vendas.ver e vendas.vendas.ver). A lista completa é o relatório clientes-rfm, em gerar_relatorio.", Annotations: ro},
		func(ctx context.Context, in CarteiraClienteIn) (relatorios.RFMCliente, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return relatorios.RFMCliente{}, err
			}
			return d.Relatorios.RFMDoCliente(ctx, id)
		})
}
