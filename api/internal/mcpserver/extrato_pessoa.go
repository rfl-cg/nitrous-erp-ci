package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
)

type ExtratoPessoaIn struct {
	PessoaID string `json:"pessoa_id" jsonschema:"id (uuid) do cliente ou do fornecedor"`
	De       string `json:"de,omitempty" jsonschema:"início do período AAAA-MM-DD (padrão: 90 dias antes do fim)"`
	Ate      string `json:"ate,omitempty" jsonschema:"fim do período AAAA-MM-DD (padrão: hoje)"`
}

// addExtratoPessoa (CAD-03): só leitura, no mesmo service da tela; o envio por e-mail fica na tela.
func addExtratoPessoa(b *builder, d Deps) {
	b.em(acesso.IAFinanceiro)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "extrato_pessoa", Description: "Extrato de um cliente ou fornecedor no período: saldo anterior, contas emitidas (débito), baixas (crédito), saldo corrente, saldo final, valores vencidos e, no cliente, limite de crédito, em uso e disponível. Devoluções e vales aparecem como informação. Exibe apenas as lojas a que o usuário tem acesso. Exige as permissões de ver o cadastro e as contas a receber (cliente) ou a pagar (fornecedor); o de cliente exige também o acesso aos dados de crédito.", Annotations: ro},
		func(ctx context.Context, in ExtratoPessoaIn) (financeiro.ExtratoPessoa, error) {
			id, err := uid(in.PessoaID, "pessoa_id")
			if err != nil {
				return financeiro.ExtratoPessoa{}, err
			}
			return d.Financeiro.ExtratoDaPessoa(ctx, id, financeiro.ExtratoPessoaInput{De: in.De, Ate: in.Ate})
		})
}
