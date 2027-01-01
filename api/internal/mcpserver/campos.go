package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/acesso"
)

type MeusCamposProtegidosIn struct{}

// addCampos (PERM-17): o agente só lê as restrições de campo de quem o conectou, para explicar por que um valor veio mascarado ou não veio.
// Mudar o modo de alguém é decisão do dono pela tela de grupos; «Mostrar» um campo é ato de pessoa (o agente não revela).
func addCampos(b *builder, d Deps) {
	b.em(acesso.IANucleo) // ferramenta de explicação (§23.8, regra 3)
	def(b, &mcp.Tool{Name: "meus_campos_protegidos", Description: "Mostra as classes de dado sensível (custo, comissão, dados pessoais, contato, crédito, bancário, funcionário) que vêm mascaradas ou ocultas para o usuário que conectou o agente. Campos ocultos não aparecem nas respostas (veja «campos_ocultos») e mascarados vêm com «•»: não invente o valor nem salve a máscara. Somente leitura; não exige permissão.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ MeusCamposProtegidosIn) (iam.AcessoMeusCampos, error) {
			return d.IAM.MeusCampos(ctx)
		})
}
