package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/calendario"
	"nitrous/api/internal/platform/acesso"
)

// FIS-03: calendário de obrigações fiscais (só leitura). Mesmo service da camada «Obrigações» da Agenda e do cartão do Painel.

type ListarObrigacoesFiscaisIn struct {
	De     string `json:"de,omitempty" jsonschema:"AAAA-MM-DD (padrão: hoje)"`
	Ate    string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD, inclusive (padrão: 30 dias depois de «de»)"`
	LojaID string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja (padrão: todas as lojas a que o token tem acesso)"`
}

func addObrigacoes(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	def(b, &mcp.Tool{Name: "listar_obrigacoes_fiscais", Description: "Lista as próximas obrigações fiscais das lojas (DAS do Simples Nacional, PIS e Cofins, IRPJ e CSLL) pelo regime tributário de cada loja, com o vencimento já ajustado para dia útil pela regra de cada obrigação, a data da lei, a norma e a página oficial onde foi verificada. Somente leitura: nada é pago nem enviado, e as datas são um guia (confirme com a contabilidade). Exige permissão de ver notas fiscais, notas de serviço ou relatórios fiscais.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarObrigacoesFiscaisIn) (calendario.Lista, error) {
			return d.Obrigacoes.Listar(ctx, in.De, in.Ate, in.LojaID)
		})
}
