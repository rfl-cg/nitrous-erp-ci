package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type CriarLinkPagamentoIn struct {
	LancamentoID string `json:"lancamento_id,omitempty" jsonschema:"id (uuid) da conta a receber em aberto: o link é gerado com o saldo dela"`
	PedidoID     string `json:"pedido_id,omitempty" jsonschema:"id (uuid) da venda: usa a parcela em aberto dela (se houver mais de uma, informe também lancamento_id). Informe lancamento_id ou pedido_id"`
	ExpiraHoras  int    `json:"expira_horas,omitempty" minimum:"1" maximum:"720" jsonschema:"validade do link em horas (1 a 720); padrão 168 (7 dias)"`
}

type LinksPagamentoOut struct {
	Links []financeiro.MPLink `json:"links"`
}

// addMercadoPago registra o link de pagamento do Mercado Pago (MP-01). Mesmo service do HTTP; o cliente paga na página do
// Mercado Pago (Pix ou cartão): nenhum dado de cartão passa pelo Nitrous nem pelo agente. Conectar a conta fica só na tela.
type pendenciasLinkOut struct {
	Links []financeiro.MPLinkPendente `json:"links"`
	Total int                         `json:"total"`
}

type pendenciasPointOut struct {
	Cobrancas []financeiro.MPPointPendente `json:"cobrancas"`
}

type EnviarLinkPagamentoIn struct {
	ID   string `json:"id" jsonschema:"id (uuid) do link de pagamento"`
	Para string `json:"para,omitempty" jsonschema:"e-mail do destinatário; vazio: o e-mail do cliente da conta"`
}

func addMercadoPago(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "criar_link_pagamento", Description: "Cria um link de pagamento do Mercado Pago (Pix e cartão, página do próprio Mercado Pago) para o saldo de uma conta a receber (lancamento_id) ou da parcela em aberto de uma venda (pedido_id). O pagamento aprovado é verificado no Mercado Pago e baixa o recebimento automaticamente; valor diferente ou reembolso vão para conferência. Solicitar novamente com o link ainda ativo devolve o mesmo. Exige integracoes.mercadopago.cobrar e financeiro.receber.ver; pela chave de API (mcp:write) gera um pedido de aprovação humana.", Annotations: escrita},
		func(ctx context.Context, in CriarLinkPagamentoIn) (financeiro.MPLink, error) {
			if in.PedidoID != "" {
				pid, err := uid(in.PedidoID, "pedido_id")
				if err != nil {
					return financeiro.MPLink{}, err
				}
				var alvo *uuid.UUID
				if in.LancamentoID != "" {
					l, err := uid(in.LancamentoID, "lancamento_id")
					if err != nil {
						return financeiro.MPLink{}, err
					}
					alvo = &l
				}
				return d.Financeiro.CriarLinkMPDaVenda(ctx, pid, financeiro.MPLinkVendaInput{LancamentoID: alvo, ExpiraHoras: in.ExpiraHoras})
			}
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return financeiro.MPLink{}, err
			}
			return d.Financeiro.CriarLinkMP(ctx, financeiro.MPLinkInput{LancamentoID: id, ExpiraHoras: in.ExpiraHoras})
		})
	def(b, &mcp.Tool{Name: "status_link_pagamento", Description: "Mostra um link de pagamento do Mercado Pago: situação (ativa, paga, conferência, expirada, cancelada), valor pago, reembolso, taxa e o motivo da conferência. Somente leitura; exige financeiro.receber.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in IDIn) (financeiro.MPLink, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.MPLink{}, err
			}
			return d.Financeiro.ObterLinkMP(ctx, id)
		})
	def(b, &mcp.Tool{Name: "enviar_link_pagamento_email", Annotations: escrita, Description: "Envia efetivamente ao cliente, por e-mail, o link de pagamento do Mercado Pago que já está ativo (id do link, de listar_links_pagamento), com o modelo de e-mail «link_pagamento»; o envio entra no histórico. Não cria cobrança. Sai e-mail: o agente só pede e o envio acontece quando uma pessoa aprova o pedido na fila de aprovações, mesmo com a classe liberada. Exige cobrar ou editar contas a receber, e vê-las."},
		func(ctx context.Context, in EnviarLinkPagamentoIn) (financeiro.EnvioDocumento, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.EnvioDocumento{}, err
			}
			return d.Financeiro.EnviarLinkMP(ctx, id, financeiro.EnvioDocumentoInput{Para: in.Para})
		})
	def(b, &mcp.Tool{Name: "listar_links_pagamento", Description: "Lista os links de pagamento do Mercado Pago de uma conta a receber, do mais recente para o mais antigo. Somente leitura; exige financeiro.receber.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber"`
		}) (LinksPagamentoOut, error) {
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return LinksPagamentoOut{}, err
			}
			l, err := d.Financeiro.ListarLinksMP(ctx, id)
			return LinksPagamentoOut{Links: l}, err
		})
	def(b, &mcp.Tool{Name: "listar_links_pagamento_pendentes", Description: "Lista os links de pagamento com valor recebido e ainda sem baixa (inclusive de conta cancelada ou excluída), com o número da conta e o total (por página: page e per_page, 30 por padrão). Marcar como resolvido é feito apenas por um usuário, na tela. Somente leitura; exige financeiro.receber.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			Page    int `json:"page,omitempty" jsonschema:"página, começa em 1"`
			PerPage int `json:"per_page,omitempty" jsonschema:"itens por página, 30 por padrão, até 500"`
		}) (pendenciasLinkOut, error) {
			r, err := d.Financeiro.PendenciasLinkMP(ctx, in.Page, in.PerPage)
			return pendenciasLinkOut{Links: r.Items, Total: r.Total}, err
		})
	def(b, &mcp.Tool{Name: "listar_links_pagamento_venda", Description: "Lista as parcelas da venda com o saldo, se está em aberto e o link de pagamento do Mercado Pago mais recente de cada uma (MP-02b). Use para localizar o lancamento_id da parcela antes de criar_link_pagamento com pedido_id. Somente leitura; exige financeiro.receber.ver e vendas.vendas.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			PedidoID string `json:"pedido_id" jsonschema:"id (uuid) da venda"`
		}) (financeiro.MPVenda, error) {
			id, err := uid(in.PedidoID, "pedido_id")
			if err != nil {
				return financeiro.MPVenda{}, err
			}
			return d.Financeiro.LinksMPDaVenda(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_cobrancas_point", Description: "Mostra as cobranças na maquininha Point (Mercado Pago) de uma conta a receber: situação (aberta, paga, conferência, falhou, cancelada, expirada, estornada), valor, motivo e a data de liberação do valor. Enviar ou cancelar cobrança é feito apenas por um usuário, na tela. Somente leitura; exige financeiro.receber.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in struct {
			LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta a receber"`
		}) (financeiro.MPPointLancamento, error) {
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return financeiro.MPPointLancamento{}, err
			}
			return d.Financeiro.PointDoLancamento(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_cobrancas_point_pendentes", Description: "Mostra as cobranças na maquininha Point que ainda dependem de um usuário ou do Mercado Pago (sendo enviadas, abertas, em conferência, ou pagas de uma conta que foi excluída), com o número da conta. A resolução é feita apenas por um usuário, na tela. Somente leitura; exige financeiro.receber.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (pendenciasPointOut, error) {
			r, err := d.Financeiro.PendenciasPointMP(ctx)
			return pendenciasPointOut{Cobrancas: r}, err
		})
}
