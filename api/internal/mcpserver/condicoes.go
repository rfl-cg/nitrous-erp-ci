package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type ListarCondicoesIn struct {
	Busca  string `json:"busca,omitempty" jsonschema:"parte do nome"`
	Ativas bool   `json:"ativas,omitempty" jsonschema:"apenas as ativas (disponíveis em venda, compra ou lançamento)"`
}

type SimularCondicaoIn struct {
	CondicaoID string `json:"condicao_id" jsonschema:"id (uuid) da condição de pagamento (listar_condicoes_pagamento)"`
	Valor      string `json:"valor" jsonschema:"total a parcelar, em reais"`
	Emissao    string `json:"emissao,omitempty" jsonschema:"AAAA-MM-DD; vazio: hoje"`
}

type VerCondicaoIn struct {
	CondicaoID string `json:"condicao_id" jsonschema:"id (uuid) da condição de pagamento (listar_condicoes_pagamento)"`
}

type SalvarCondicaoPagamentoIn struct {
	ID       string                    `json:"id,omitempty" jsonschema:"id (uuid) da condição a editar; vazio: criar uma nova"`
	Condicao condicoes.CondicaoEntrada `json:"condicao" jsonschema:"os dados da condição (nome, parcelas com prazo e percentual que somam 100, desconto por antecipação, ajuste do vencimento); na edição substitui tudo, e em condicao.versao envie o atualizado_em lido em ver_condicao_pagamento"`
}

type DescontoAntecipacaoIn struct {
	LancamentoID string `json:"lancamento_id" jsonschema:"id (uuid) da conta (a pagar ou a receber)"`
	Data         string `json:"data,omitempty" jsonschema:"dia do pagamento (AAAA-MM-DD); vazio: hoje"`
	Valor        string `json:"valor,omitempty" jsonschema:"quanto da conta seria pago; vazio: o saldo"`
}

// addCondicoes: condições de pagamento e desconto por antecipação (OE-11) e o cadastro da condição (MCP-38). A venda e a compra geram
// as parcelas pela condição (condicao_pagamento_id), e a baixa lança o desconto que a pessoa confirmar.
func addCondicoes(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "listar_condicoes_pagamento", Description: "Lista as condições de pagamento da empresa (30/60/90, entrada + parcelas, dia fixo…) com prazos, percentuais e desconto por antecipação. A padrão vem primeiro. Use o id em condicao_pagamento_id ao criar venda, orçamento ou compra.", Annotations: ro},
		func(ctx context.Context, in ListarCondicoesIn) ([]condicoes.CondicaoPagamento, error) {
			return d.Condicoes.Listar(ctx, in.Busca, in.Ativas)
		})
	def(b, &mcp.Tool{Name: "simular_condicao_pagamento", Description: "Mostra as parcelas (vencimento, percentual, valor e desconto por antecipação) que uma condição de pagamento geraria para um total e uma data de emissão. Os centavos restantes são somados à última parcela. Não salva nada.", Annotations: ro},
		func(ctx context.Context, in SimularCondicaoIn) (condicoes.SimulacaoCondicao, error) {
			id, err := uid(in.CondicaoID, "condicao_id")
			if err != nil {
				return condicoes.SimulacaoCondicao{}, err
			}
			return d.Condicoes.Simular(ctx, condicoes.SimulacaoCondicaoEntrada{CondicaoID: &id, Valor: in.Valor, Emissao: in.Emissao})
		})
	def(b, &mcp.Tool{Name: "calcular_desconto_antecipacao", Description: "Calcula o desconto por antecipação de pagar uma conta (a pagar ou a receber) numa data. Aplica-se apenas até o último dia da janela (nunca depois do vencimento); depois do vencimento aplicam-se a multa e os juros de atraso, nunca os dois. É o mesmo valor sugerido na baixa.", Annotations: ro},
		func(ctx context.Context, in DescontoAntecipacaoIn) (condicoes.DescontoAntecipacao, error) {
			id, err := uid(in.LancamentoID, "lancamento_id")
			if err != nil {
				return condicoes.DescontoAntecipacao{}, err
			}
			return d.Condicoes.Desconto(ctx, id, in.Data, in.Valor)
		})
	def(b, &mcp.Tool{Name: "ver_condicao_pagamento", Description: "Devolve uma condição de pagamento: nome, se está ativa e se é a padrão, o desconto por antecipação, o ajuste do vencimento e as parcelas (base, dias, meses e percentual), com o atualizado_em para a edição. Para a lista, use listar_condicoes_pagamento.", Annotations: ro},
		func(ctx context.Context, in VerCondicaoIn) (condicoes.CondicaoPagamento, error) {
			id, err := uid(in.CondicaoID, "condicao_id")
			if err != nil {
				return condicoes.CondicaoPagamento{}, err
			}
			return d.Condicoes.Obter(ctx, id)
		})
	def(b, &mcp.Tool{Name: "salvar_condicao_pagamento", Description: "Cria uma condição de pagamento (sem id) ou edita uma (com id; na edição envie todos os campos e o atualizado_em lido em condicao.versao para não sobrescrever a edição de outro usuário). Os percentuais das parcelas precisam somar 100, e tornar a condição a padrão muda a sugestão de toda venda e compra nova. Para duplicar, envie os mesmos dados sem id e com outro nome. Requer escopo mcp:write e financeiro.auxiliares.criar ou editar.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in SalvarCondicaoPagamentoIn) (condicoes.CondicaoPagamento, error) {
			id, err := uidDeRegistroOpcional(in.ID, "id")
			if err != nil {
				return condicoes.CondicaoPagamento{}, err
			}
			if id == uuid.Nil {
				return d.Condicoes.Criar(ctx, in.Condicao)
			}
			return d.Condicoes.Atualizar(ctx, id, in.Condicao)
		})
}
