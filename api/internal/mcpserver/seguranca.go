package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/seguranca"
)

type ListarAlertasSegurancaIn struct {
	Tipo       string `json:"tipo,omitempty" jsonschema:"chave do tipo de alerta (login_forca_bruta, login_aparelho_novo, permissao_alterada, varredura_rotas...); vazio = todos"`
	Severidade string `json:"severidade,omitempty" jsonschema:"alta, media ou baixa"`
	De         string `json:"de,omitempty" jsonschema:"AAAA-MM-DD"`
	Ate        string `json:"ate,omitempty" jsonschema:"AAAA-MM-DD"`
	Page       int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

// addSeguranca (S-09): agentes só leem os alertas; configurar quem recebe é da tela, para o agente não se autoalertar nem calar o aviso.
// A chave mcp:read não leva config.seguranca (SEG-17): a ferramenta só responde com sessão da pessoa (OAuth/tela) que tenha a permissão.
func addSeguranca(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "listar_alertas_seguranca", Description: "Lista os alertas de segurança da empresa (tentativas de senha errada, administrador entrando de aparelho novo, mudança de permissões, 2FA desligado, chave de API criada, varredura de rotas), mais recentes primeiro, guardados por 90 dias. O IP vem mascarado e nunca há senha ou token. Somente leitura. Exige a permissão de segurança da pessoa: chave de API só de leitura (mcp:read) recebe 403, veja na tela Configurações › Segurança.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarAlertasSegurancaIn) (seguranca.AlertasSegurancaPagina, error) {
			return d.Seguranca.Listar(ctx, seguranca.Filtro{Tipo: in.Tipo, Severidade: in.Severidade, De: in.De, Ate: in.Ate, Page: in.Page})
		})
}
