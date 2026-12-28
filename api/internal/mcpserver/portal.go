package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/portal"
)

type EnviarPortalIn struct {
	ClienteID    string `json:"cliente_id" jsonschema:"id (uuid) do cliente"`
	Canal        string `json:"canal" jsonschema:"email ou whatsapp"`
	ValidadeDias int    `json:"validade_dias,omitempty" jsonschema:"7, 30 ou 90 dias; vazio: 30"`
}

// addPortal: portal do cliente (CLI-01). O mesmo service do HTTP. O MCP só envia por e-mail ou WhatsApp: o link nunca volta
// para o agente (só o cliente o recebe).
func addPortal(b *builder, d Deps) {
	b.em(acesso.IACadastros)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	escrita := &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}
	def(b, &mcp.Tool{Name: "listar_portal_cliente", Description: "Lista os links do portal de um cliente (canal, destino mascarado, validade, último acesso, situação). Nunca mostra o link.", Annotations: ro},
		func(ctx context.Context, in IDIn) ([]portal.LinkPortal, error) {
			id, err := uid(in.ID, "id")
			if err != nil {
				return nil, err
			}
			return d.Portal.Listar(ctx, id)
		})
	def(b, &mcp.Tool{Name: "enviar_portal_cliente", Description: "Envia ao cliente o link do portal (2ª via de boletos, notas, pedidos e vales) por e-mail ou WhatsApp. O WhatsApp só é enviado com o canal e a chave geral ativados e com o consentimento do cliente. O link anterior deixa de ser válido. Pela chave de API (mcp:write) gera um pedido de aprovação. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar».", Annotations: escrita},
		func(ctx context.Context, in EnviarPortalIn) (portal.EnvioPortal, error) {
			id, err := uid(in.ClienteID, "cliente_id")
			if err != nil {
				return portal.EnvioPortal{}, err
			}
			if in.Canal != portal.CanalEmail && in.Canal != portal.CanalWhatsApp {
				return portal.EnvioPortal{}, apperr.InvalidMsg("canal deve ser email ou whatsapp")
			}
			return d.Portal.Enviar(ctx, id, portal.EnviarPortalInput{Canal: in.Canal, ValidadeDias: in.ValidadeDias})
		})
}
