package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/onboarding"
	"nitrous/api/internal/platform/acesso"
)

func addOnboarding(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "onboarding_status", Description: "Andamento da configuração inicial do Nitrous (Configurar o Nitrous): cada passo com o estado efetivo (feito, pulado ou pendente; feito também quando o dado já existe), a porcentagem, o passo onde parou e os ramos de venda da empresa. Serve para dizer «falta configurar as notas» e levar até /configurar?passo=…", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (onboarding.StatusOnboarding, error) {
			return d.Onboarding.Status(ctx)
		})
}
