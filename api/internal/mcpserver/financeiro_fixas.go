package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/idempotencia"
)

// MCP-05: contas fixas e transferências entre contas. Movimentam dinheiro (geram faturas a pagar e baixas já quitadas): risco alto no
// catálogo de escritas, aprovação humana pela classe «financeiro», e o fechamento do período e as permissões são os do financeiro.Service,
// as mesmas recusas da tela.

type ListarContasFixasIn struct {
	Busca    string `json:"busca,omitempty" jsonschema:"parte da descrição"`
	Situacao string `json:"situacao,omitempty" jsonschema:"ativa, pausada ou encerrada; vazio: todas"`
	LojaID   string `json:"loja_id,omitempty" jsonschema:"uuid de uma loja, ou todas para todas as lojas; vazio: a loja da chave"`
	Pagina   int    `json:"pagina,omitempty" jsonschema:"página, a partir de 1"`
}

type SalvarContaFixaIn struct {
	ID             string                    `json:"id,omitempty" jsonschema:"id (uuid) da conta fixa a editar; vazio: criar uma nova"`
	Conta          financeiro.ContaFixaInput `json:"conta" jsonschema:"os dados da conta fixa (descrição, valor, plano de contas ou rateio, data de competência, forma, conta bancária, periodicidade, primeiro vencimento e repetição); na edição substitui tudo (sem rateio = remove o rateio; sem competencia = cada fatura usa o vencimento). Em conta.versao, envie o atualizado_em lido em ver_conta_fixa. Na criação, gerar_agora (padrão: sim) já gera a primeira fatura em Contas a pagar"`
	IdempotencyKey string                    `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência na criação (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type GerarFaturaContaFixaIn struct {
	ID             string `json:"id" jsonschema:"id (uuid) da conta fixa (listar_contas_fixas)"`
	IdempotencyKey string `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

type ListarTransferenciasContasIn struct {
	Pagina    int `json:"pagina,omitempty" jsonschema:"página, a partir de 1"`
	PorPagina int `json:"por_pagina,omitempty" jsonschema:"itens por página (1 a 200); vazio: o padrão da empresa"`
}

type TransferirEntreContasIn struct {
	Transferencia  financeiro.TransferenciaContasInput `json:"transferencia" jsonschema:"conta de origem, conta de destino, valor e forma de pagamento (disponível para pagar e receber); datas e plano de contas são opcionais"`
	IdempotencyKey string                              `json:"idempotency_key,omitempty" jsonschema:"chave de idempotência (até 64 caracteres): repetir a chamada com a mesma chave e o mesmo conteúdo devolve a mesma resposta, sem gravar novamente"`
}

func addFinanceiroFixas(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	f := d.Financeiro

	// Contas fixas (só a pagar)
	def(b, &mcp.Tool{Name: "listar_contas_fixas", Description: "Lista as contas fixas a pagar (aluguel, assinaturas…): periodicidade, próximo vencimento, quantas faturas já geraram e a situação (ativa, pausada ou encerrada). 25 por página.", Annotations: ro},
		func(ctx context.Context, in ListarContasFixasIn) (financeiro.PaginaFixas, error) {
			return f.ListarFixas(ctx, financeiro.FiltroFixas{Q: in.Busca, Situacao: in.Situacao, LojaID: in.LojaID, Page: in.Pagina})
		})
	def(b, &mcp.Tool{Name: "ver_conta_fixa", Description: "Uma conta fixa com a série, o próximo vencimento e as faturas geradas; use o atualizado_em como versao ao editar.", Annotations: ro},
		func(ctx context.Context, in IDIn) (financeiro.ContaFixa, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ContaFixa{}, err
			}
			return f.ObterFixa(ctx, id)
		})
	def(b, &mcp.Tool{Name: "salvar_conta_fixa", Description: "Cria (sem id) ou edita uma conta fixa a pagar. Na criação, já gera a primeira fatura em Contas a pagar (gerar_agora, padrão sim), recusada se o mês estiver fechado, como na tela. Aceita rateio entre planos de contas e centros de custo, que cada fatura gerada recebe. Na edição, as faturas já geradas não são alteradas. Requer escopo mcp:write; movimenta valores, por isso o pedido aguarda a aprovação de uma pessoa.", Annotations: escrita},
		func(ctx context.Context, in SalvarContaFixaIn) (financeiro.ContaFixa, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return financeiro.ContaFixa{}, err
			}
			if id == uuid.Nil {
				ctx, err := idempotencia.ComChave(ctx, "mcp:criar-conta-fixa", in.IdempotencyKey, in.Conta)
				if err != nil {
					return financeiro.ContaFixa{}, err
				}
				return f.CriarFixa(ctx, in.Conta)
			}
			return f.AtualizarFixa(ctx, id, in.Conta)
		})
	def(b, &mcp.Tool{Name: "excluir_conta_fixa", Description: "Exclui uma conta fixa; as faturas já geradas em Contas a pagar são mantidas. Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		excluirFin(f.ExcluirFixa))
	def(b, &mcp.Tool{Name: "pausar_conta_fixa", Description: "Pausa uma conta fixa: ela para de gerar faturas até ser reativada (recusa a que já está pausada ou encerrada). Sem conferência de versão. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in IDIn) (financeiro.ContaFixa, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ContaFixa{}, err
			}
			return f.AlterarSituacaoFixa(ctx, id, true)
		})
	def(b, &mcp.Tool{Name: "reativar_conta_fixa", Description: "Reativa uma conta fixa pausada. O próximo vencimento não muda: se ele já tiver passado, a próxima geração (gerar_faturas_contas_fixas) cria de uma só vez as faturas atrasadas, até 24 por conta. Sem conferência de versão. Requer escopo mcp:write.", Annotations: escrita},
		func(ctx context.Context, in IDIn) (financeiro.ContaFixa, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ContaFixa{}, err
			}
			return f.AlterarSituacaoFixa(ctx, id, false)
		})
	def(b, &mcp.Tool{Name: "gerar_fatura_conta_fixa", Description: "Gera imediatamente a próxima fatura de uma conta fixa ativa, mesmo antes da data de geração: cria uma conta a pagar e avança o próximo vencimento. Recusa conta pausada, com as repetições concluídas, ou cujo vencimento cai em mês fechado. Sem conferência de versão. Requer escopo mcp:write; movimenta valores, por isso o pedido aguarda a aprovação de uma pessoa.", Annotations: escrita},
		func(ctx context.Context, in GerarFaturaContaFixaIn) (financeiro.ContaFixa, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return financeiro.ContaFixa{}, err
			}
			ctx, err = idempotencia.ComChave(ctx, "mcp:gerar-fatura-conta-fixa", in.IdempotencyKey, map[string]string{"id": id.String()})
			if err != nil {
				return financeiro.ContaFixa{}, err
			}
			return f.GerarAgora(ctx, id)
		})
	def(b, &mcp.Tool{Name: "gerar_faturas_contas_fixas", Description: "Gera as faturas de todas as contas fixas ativas da EMPRESA INTEIRA (todas as lojas, não só a da chave) que já atingiram a data de geração (vencimento menos os dias antes). Uma fatura por vencimento: rodar novamente não duplica; conta cuja próxima fatura cai em mês fechado não é gerada. Devolve quantas faturas criou. Sem conferência de versão. Requer escopo mcp:write; o pedido aguarda a aprovação de uma pessoa.", Annotations: escrita},
		func(ctx context.Context, _ struct{}) (financeiro.GeracaoFixas, error) {
			return f.GerarFixas(ctx)
		})

	// Transferências entre contas
	def(b, &mcp.Tool{Name: "transferir_entre_contas", Description: "Transfere dinheiro entre duas contas bancárias: cria uma despesa quitada na origem e uma receita quitada no destino (as duas aparecem no extrato e nos saldos). Recusa origem igual ao destino e data em mês fechado, como na tela. Requer escopo mcp:write; movimenta valores, por isso o pedido aguarda a aprovação de uma pessoa.", Annotations: escrita},
		func(ctx context.Context, in TransferirEntreContasIn) (financeiro.TransferenciaContas, error) {
			ctx, err := idempotencia.ComChave(ctx, "mcp:transferir-entre-contas", in.IdempotencyKey, in.Transferencia)
			if err != nil {
				return financeiro.TransferenciaContas{}, err
			}
			return f.Transferir(ctx, in.Transferencia)
		})
	def(b, &mcp.Tool{Name: "listar_transferencias_contas", Description: "Transferências entre contas da loja da chave, da mais nova à mais antiga, com os dois lançamentos de cada uma.", Annotations: ro},
		func(ctx context.Context, in ListarTransferenciasContasIn) (financeiro.PaginaTransferencias, error) {
			return f.ListarTransferencias(ctx, in.Pagina, in.PorPagina)
		})
	def(b, &mcp.Tool{Name: "excluir_transferencia_contas", Description: "Desfaz uma transferência (id da listar_transferencias_contas): estorna as baixas e exclui os dois lançamentos, devolvendo o dinheiro às contas. Recusa em mês fechado. Sem conferência de versão. Requer escopo mcp:write.", Annotations: destrutiva},
		excluirFin(f.ExcluirTransferencia))
}
