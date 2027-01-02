package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/relatorios"
)

// ProjecaoFinanceiraIn são os filtros da ferramenta projecao_financeira (LX-14f), os mesmos do relatório «projecoes».
type ProjecaoFinanceiraIn struct {
	LojaID      string `json:"loja_id,omitempty" jsonschema:"id da loja ou \"todas\" (padrão: todas as lojas do usuário)"`
	DataBase    string `json:"data_base,omitempty" jsonschema:"data de partida AAAA-MM-DD (padrão: hoje)"`
	VendasPct   string `json:"vendas_pct,omitempty" jsonschema:"Simulação: variação das vendas, em % (−100 a 500; padrão 0)"`
	DespesasPct string `json:"despesas_pct,omitempty" jsonschema:"Simulação: variação das despesas, em % (−100 a 500; padrão 0)"`
	CustosFixos string `json:"custos_fixos,omitempty" jsonschema:"custos fixos por mês, em reais, para o ponto de equilíbrio (padrão: a média das despesas recorrentes)"`
}

func addProjecoes(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	def(b, &mcp.Tool{Name: "projecao_financeira", Description: "Projeções financeiras: previsão de fechamento do mês (receitas, despesas e resultado até hoje e projetados até o último dia), o caixa dos próximos 90 dias em três cenários (pessimista, esperado e otimista, com o atraso médio de pagamento dos clientes do Aging a receber), o ponto de equilíbrio por mês (apenas com a permissão de custos) e o «E se»: o efeito de uma variação de X% nas vendas ou nas despesas. Considera o que já está lançado (contas a receber e a pagar, faturas de cartão abertas) e o saldo das contas. Mesmo relatório «projecoes» de Relatórios › Financeiro; apenas as lojas permitidas ao usuário.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ProjecaoFinanceiraIn) (relatorios.RelatorioResultado, error) {
			f := map[string]string{"loja_id": in.LojaID, "data_base": in.DataBase, "vendas_pct": in.VendasPct, "despesas_pct": in.DespesasPct, "custos_fixos": in.CustosFixos}
			return d.Relatorios.Gerar(ctx, relatorios.RelatorioProjecoesID, relatorios.Pedido{Filtros: f, PerPage: 500})
		})
}
