package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/liberacao"
	"nitrous/api/internal/platform/acesso"
)

type ServicosDoPlanoIn struct{}

type ServicosDoPlanoOut struct {
	BloqueioAtivo bool                         `json:"bloqueio_ativo" jsonschema:"o bloqueio de serviços está ativado; falso: nenhum serviço é recusado"`
	Servicos      []liberacao.ServicoDaEmpresa `json:"servicos" jsonschema:"serviços e se a empresa os tem (contratado)"`
}

// addServicosDoPlano (MCP-71A): o agente consulta os serviços do plano antes de tentar usá-los, pelo mesmo service da página do ERP.
func addServicosDoPlano(b *builder, d Deps) {
	b.em(acesso.IASistema) // o plano da empresa, no mesmo módulo de ver_plano_da_empresa
	def(b, &mcp.Tool{Name: "consultar_servicos_do_plano", Description: "Lista os serviços do plano da empresa (Fiscal, Marketing e outros) e se cada um está contratado. Use antes de criar ou emitir em um serviço: com o bloqueio ativado, criar, editar e emitir num serviço não contratado é recusado (ler e exportar continuam). Somente leitura; não exige permissão.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ ServicosDoPlanoIn) (ServicosDoPlanoOut, error) {
			s, err := d.Liberacao.Servicos(ctx)
			return ServicosDoPlanoOut{BloqueioAtivo: s.Ativo, Servicos: s.Servicos}, err
		})
}
