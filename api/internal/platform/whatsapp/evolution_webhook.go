package whatsapp

import (
	"context"
	"log/slog"
	"net/http"
)

// garantirWebhook (WA-02) diz à Evolution para entregar as mensagens RECEBIDAS (evento MESSAGES_UPSERT) em WebhookURL, mandando o segredo
// em `Authorization: Bearer ...` (campo `headers` do webhook da instância; a Evolution não assina o corpo). Roda a cada «Conectar» da tela
// da plataforma e é idempotente. Falha só vira aviso: o envio de códigos não depende disto.
// Formato (POST /webhook/set/{instancia}, objeto `webhook` com enabled, url, headers, byEvents, base64, events) conforme
// https://doc.evolution-api.com/v2/ e https://github.com/EvolutionAPI/evolution-api/pull/1318; conferir na primeira conexão real.
func (e *Evolution) garantirWebhook(ctx context.Context) {
	if e.WebhookURL == "" || e.WebhookSegredo == "" {
		return
	}
	eventos := e.WebhookEventos
	if len(eventos) == 0 {
		eventos = []string{"MESSAGES_UPSERT", "CONNECTION_UPDATE"} // CONNECTION_UPDATE: estado da conexão no console (WA-03)
	}
	cab := map[string]string{"Authorization": "Bearer " + e.WebhookSegredo, "Content-Type": "application/json"}
	for k, v := range e.WebhookCabecalhos {
		cab[k] = v
	}
	corpo := map[string]any{"webhook": map[string]any{
		"enabled":  true,
		"url":      e.WebhookURL,
		"headers":  cab,
		"byEvents": false,
		"base64":   false,
		"events":   eventos,
	}}
	if _, err := e.chamar(ctx, "a configuração do webhook", http.MethodPost, "/webhook/set/"+e.inst(), corpo, nil); err != nil {
		slog.WarnContext(ctx, "whatsapp: não consegui configurar o webhook da Evolution (o Assistente por WhatsApp não receberá mensagens)", "erro", err.Error())
	}
}
