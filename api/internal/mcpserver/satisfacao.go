package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/satisfacao"
)

type ResultadoSatisfacaoIn struct {
	De  string `json:"de,omitempty" jsonschema:"início do período (AAAA-MM-DD); vazio = início do mês"`
	Ate string `json:"ate,omitempty" jsonschema:"fim do período (AAAA-MM-DD); vazio = hoje"`
}

// addSatisfacao: resultado da pesquisa de satisfação pós-venda (NPS-01). Só leitura: ligar a pesquisa dispara e-mails a clientes
// e fica na tela de Configurações.
func addSatisfacao(b *builder, d Deps) {
	b.em(acesso.IACRM)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "resultado_satisfacao", Description: "Mostra o resultado da pesquisa de satisfação pós-venda no período: pesquisas enviadas, respostas, nota média, NPS (promotores menos detratores, de -100 a 100) e as quebras por mês, loja e vendedor. Não altera nada.", Annotations: ro},
		func(ctx context.Context, in ResultadoSatisfacaoIn) (satisfacao.ResultadoSatisfacao, error) {
			return d.Satisfacao.Resultado(ctx, in.De, in.Ate)
		})
}
