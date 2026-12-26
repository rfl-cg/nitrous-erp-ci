package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/flex"
	"nitrous/api/internal/platform/acesso"
)

type SaldoFlexIn struct {
	FuncionarioID string `json:"funcionario_id,omitempty" jsonschema:"id (uuid) do funcionário; vazio = o do usuário da chave (se houver)"`
	Periodo       string `json:"periodo,omitempty" jsonschema:"AAAA-MM; vazio = o mês corrente"`
	Pagina        int    `json:"pagina,omitempty" jsonschema:"página do extrato (começa em 1)"`
}

// SaldoFlexOut é o saldo do mês e o extrato (só leitura).
type SaldoFlexOut struct {
	Ativo   bool             `json:"ativo"`
	Extrato flex.FlexExtrato `json:"extrato"`
}

// addFlex (CRM-G11): agentes só leem o saldo flex e o extrato. Ligar, definir a verba e ajustar são decisões de uma pessoa logada.
func addFlex(b *builder, d Deps) {
	b.em(acesso.IAVendas)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "saldo_flex", Description: "Saldo flex do vendedor no mês (verba do faturamento e crédito por vender acima da tabela, menos o desconto além do teto) e o extrato dos movimentos. Zera na virada do mês.", Annotations: ro},
		func(ctx context.Context, in SaldoFlexIn) (SaldoFlexOut, error) {
			cfg, err := d.Flex.Config(ctx)
			if err != nil {
				return SaldoFlexOut{}, err
			}
			ex, err := d.Flex.Extrato(ctx, flex.FlexExtratoFiltro{FuncionarioID: in.FuncionarioID, Periodo: in.Periodo, Page: in.Pagina, PerPage: 50})
			return SaldoFlexOut{Ativo: cfg.Ativo, Extrato: ex}, err
		})
}
