package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/consultas"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/num"
)

// MCP-60: a operação de «Consultas externas» que ainda não tinha ferramenta. A permissão e o limite de consultas por usuário são os
// do service, o mesmo da rota HTTP: a ferramenta não repete nem afrouxa.

type CEPIn struct {
	CEP string `json:"cep" jsonschema:"CEP com ou sem pontuação (8 números)"`
}

func addConsultasParidade(b *builder, d Deps) {
	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "consultar_cep", Description: "Consulta o endereço de um CEP (logradouro, bairro, cidade e UF). Útil antes de criar um cliente ou fornecedor.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: num.Ptr(true)}},
		func(ctx context.Context, in CEPIn) (consultas.CEP, error) {
			return d.Consultas.CEP(ctx, in.CEP)
		})
}
