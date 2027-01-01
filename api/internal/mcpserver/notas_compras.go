package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// MCP-63: as leituras que faltavam do domínio «Fiscal: compras e lotes» (notas em lote, notas de compras, transações de pagamento e
// intermediadores). Cada uma chama o mesmo método do service da rota HTTP, que confere a permissão. As demais escritas e leituras do
// domínio ficam em fiscal.go. MCP-64: alterar e excluir intermediador e excluir transação de pagamento, só pela fila de aprovação.

type AtualizarIntermediadorIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do intermediador (listar_intermediadores)"`
	notas.IntermediadorInput
}

// LotesNotasOut é a lista dos lotes recentes (a rota HTTP devolve o vetor direto; o MCP exige um objeto).
type LotesNotasOut struct {
	Itens []notas.LoteNotas `json:"itens"`
}

func addNotasCompras(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_lotes_notas", Description: "Lista os 20 lotes de emissão de notas mais recentes da empresa (gerar_notas_em_lote e faturar_pedido_canal), com a situação e as contagens de cada um. As vendas de cada lote são retornadas em ver_lote_notas. Somente leitura.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (LotesNotasOut, error) {
			itens, err := d.Fiscal.ListarLotesNotas(ctx)
			return LotesNotasOut{Itens: itens}, err
		})
	def(b, &mcp.Tool{Name: "ver_nota_compra", Description: "Mostra uma nota de compra (XML de fornecedor) da lista de listar_notas_compras: fornecedor, chave de acesso, valor, manifestação do destinatário e a compra vinculada. Não devolve o XML. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notas.NotaCompra, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.NotaCompra{}, err
			}
			return d.Fiscal.ObterNotaCompra(ctx, id)
		})
	def(b, &mcp.Tool{Name: "ver_intermediador", Description: "Mostra um intermediador da transação (marketplace, plataforma de delivery) pelo id: nome, CNPJ e identificador no intermediador. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in IDIn) (notas.Intermediador, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return notas.Intermediador{}, err
			}
			return d.Fiscal.ObterIntermediador(ctx, id)
		})
	def(b, &mcp.Tool{Name: "listar_pix_inter_pagos", Description: "Lista as cobranças Pix do Banco Inter já pagas na loja e ainda sem transação de pagamento, com o txid, o valor e a base do prestador, para registrar em criar_transacao_pagamento (use o id em banco_api_pix_id). Lê apenas o que o ERP já armazena, não consulta o banco. Sem conta do Inter com Pix, conta_configurada é falso. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in OpcoesFiscaisIn) (notas.PixInterPagos, error) {
			loja, err := uidOpcional(in.LojaID, "loja_id")
			if err != nil {
				return notas.PixInterPagos{}, err
			}
			return d.Fiscal.ListarPixInterPagos(ctx, loja)
		})
	def(b, &mcp.Tool{Name: "ver_prontidao_vinculo_pagamento", Description: "Informa se a loja está pronta para o vínculo de pagamento (NT 2026.006): data de início da vigência, se a chave da loja está ativada, quantidade de transações e o resultado de cada verificação. Não ativa nada. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in OpcoesFiscaisIn) (notas.ProntidaoVinculoPagamento, error) {
			loja, err := uidOpcional(in.LojaID, "loja_id")
			if err != nil {
				return notas.ProntidaoVinculoPagamento{}, err
			}
			return d.Fiscal.ProntidaoVinculoPagamento(ctx, loja)
		})
	def(b, &mcp.Tool{Name: "atualizar_intermediador", Description: "Altera um intermediador da transação (envie todos os dados): o CNPJ e o identificador novos aplicam-se também aos rascunhos e nas notas rejeitadas que o usam; nota já autorizada não é alterada. Em versao, envie o atualizado_em lido em ver_intermediador. Requer escopo mcp:write; o pedido sempre aguarda a aprovação de uma pessoa.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in AtualizarIntermediadorIn) (notas.Intermediador, error) {
			id, err := uidDeRegistro(in.ID)
			if err != nil {
				return notas.Intermediador{}, err
			}
			return d.Fiscal.SalvarIntermediador(ctx, id, in.IntermediadorInput)
		})
	def(b, &mcp.Tool{Name: "excluir_intermediador", Description: "Exclui um intermediador da transação (recusa o que já está em nota). Requer escopo mcp:write; só é executada após a aprovação de uma pessoa.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return ExcluidoOut{}, err
			}
			return excluirAux(in.ID, func(id uuid.UUID) error { return d.Fiscal.ExcluirIntermediador(ctx, id) })
		})
	def(b, &mcp.Tool{Name: "excluir_transacao_pagamento", Description: "Exclui o registro de uma transação de pagamento (recusa a que está em nota ou já tem evento de vínculo enviado à SEFAZ). Requer escopo mcp:write; só é executada após a aprovação de uma pessoa.", Annotations: destrutiva},
		func(ctx context.Context, in IDIn) (ExcluidoOut, error) {
			if err := soPelaAprovacao(ctx); err != nil {
				return ExcluidoOut{}, err
			}
			return excluirAux(in.ID, func(id uuid.UUID) error { return d.Fiscal.ExcluirTransacaoPagamento(ctx, id) })
		})
}
