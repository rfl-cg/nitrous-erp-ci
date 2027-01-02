package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/telegram"
)

type EstadoTelegramIn struct{}

func addTelegram(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "estado_telegram", Description: "Situação do Telegram da empresa: se está ativado, qual bot atende (da plataforma ou próprio), quantas pessoas da equipe e quantos clientes (com consentimento) estão conectados e os problemas identificados na última verificação do bot. Nunca devolve token nem chat. Exige a permissão config.canais.ver.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ EstadoTelegramIn) (telegram.EmpresaTelegram, error) {
			return d.Telegram.Empresa(ctx)
		})
}
