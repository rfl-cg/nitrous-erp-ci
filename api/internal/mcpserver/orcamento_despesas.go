package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

type ConsultarOrcamentoDespesasIn struct {
	Ano    int    `json:"ano,omitempty" jsonschema:"ano do orçamento (padrão: o atual)"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"vazio = todos os orçamentos do ano; geral = só os de todas as lojas; ou o id de uma loja"`
}

type DefinirOrcamentoDespesasIn struct {
	Campos financeiro.OrcamentoDespesaInput `json:"campos" jsonschema:"orçamento de uma categoria (conta de pagamento do plano de contas) no ano: loja (vazio = geral), ação ao estourar (mostrar, avisar ou parar) e os 12 valores mensais em centavos. Cria ou substitui o da mesma loja, ano e categoria"`
}

// addOrcamentoDespesas (FIN-08): o mesmo service da tela. Definir o orçamento grava; pela chave de API (mcp:write) vira pedido de aprovação humana.
func addOrcamentoDespesas(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	def(b, &mcp.Tool{Name: "consultar_orcamento_despesas", Description: "Orçamento de despesas do ano: por categoria do plano de contas (e loja ou geral), o orçado de cada mês em centavos, o realizado do mês (contas a pagar pela competência, com o rateio por conta) e a ação ao estourar (mostrar, avisar ou parar). Sem orçamento cadastrado a categoria não tem limite.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ConsultarOrcamentoDespesasIn) (financeiro.OrcamentoDespesaLista, error) {
			return d.Financeiro.ListarOrcamentoDespesas(ctx, financeiro.FiltroOrcamentoDespesa{Ano: in.Ano, LojaID: in.LojaID})
		})
	def(b, &mcp.Tool{Name: "definir_orcamento_despesas", Description: "Define o orçamento de despesas de uma categoria no ano (valores mensais em centavos e a ação ao estourar). Requer escopo mcp:write; por padrão o pedido espera a aprovação de uma pessoa (veja consultar_pedido_aprovacao).", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in DefinirOrcamentoDespesasIn) (financeiro.OrcamentoDespesa, error) {
			return d.Financeiro.SalvarOrcamentoDespesa(ctx, in.Campos)
		})
}
