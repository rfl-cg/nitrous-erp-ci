package telegram

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/limite"
)

// Webhook do Telegram. A autenticidade vem do secret_token: o Telegram o repete no cabeçalho X-Telegram-Bot-Api-Secret-Token em toda
// chamada (https://core.telegram.org/bots/api#setwebhook). O segredo é conferido ANTES de ler o corpo, em tempo constante. O bot da
// plataforma usa o segredo do ambiente; cada bot próprio tem o seu (só o hash fica no banco) e o seu endereço aleatório.

const maxCorpoWebhook = 1 << 20

const cabecalhoSegredo = "X-Telegram-Bot-Api-Secret-Token"

type entradaWebhook struct {
	WebhookID string `path:"webhook_id" maxLength:"64"`
	RawBody   []byte `contentType:"application/json"`
}

// Register publica a rota do webhook (sem login: quem chama é o Telegram).
func (s *Service) Register(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "telegram-webhook", Method: http.MethodPost, Path: "/publico/telegram/{webhook_id}",
		Summary: "Receber updates do Telegram (bot da plataforma ou bot próprio)", Tags: []string{"Telegram"},
		Description:  "Chamado apenas pelo Telegram. O segredo é enviado no cabeçalho X-Telegram-Bot-Api-Secret-Token (definido no setWebhook). Responde 204 imediatamente e processa o update em segundo plano.",
		MaxBodyBytes: maxCorpoWebhook, SkipValidateBody: true, Errors: []int{401, 404, 413},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object"}}}},
		Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			ip := limite.ChaveIP(ctx.RemoteAddr()) // IPv6 agrupado pelo /64, como os demais limites por IP
			if s.limFalha.Restam(ip) <= 0 {
				ctx.SetHeader("Retry-After", "60")
				_ = huma.WriteErr(api, ctx, http.StatusTooManyRequests, "Muitas tentativas recusadas. Aguarde um minuto.")
				return
			}
			o, status := s.autenticar(ctx.Context(), ctx.Param("webhook_id"), ctx.Header(cabecalhoSegredo))
			if status != 0 {
				s.limFalha.Permitir(ip) // só as recusas gastam o limite: o Telegram, que acerta o segredo, nunca é barrado
			}
			switch status {
			case 0:
				next(huma.WithValue(ctx, chaveOrigem{}, o))
			case recusaSegredo:
				slog.WarnContext(ctx.Context(), "telegram: webhook recusado (segredo inválido)", "ip", ipMascarado(ctx.RemoteAddr()))
				_ = huma.WriteErr(api, ctx, status, "Credencial do webhook inválida.")
			default:
				_ = huma.WriteErr(api, ctx, http.StatusNotFound, "Webhook indisponível.")
			}
		}},
	}, func(ctx context.Context, in *entradaWebhook) (*struct{}, error) {
		o, ok := ctx.Value(chaveOrigem{}).(origem)
		if !ok {
			return nil, huma.Error404NotFound("Webhook indisponível.")
		}
		var u Update
		if json.Unmarshal(in.RawBody, &u) != nil {
			return nil, nil // corpo que não é nosso: responder 200 evita o Telegram insistir
		}
		s.receber(ctx, o, u)
		return nil, nil
	})
}

func chatEmTexto(c int64) string { return strconv.FormatInt(c, 10) }

// ipDe tira a porta do endereço (para o log mascarado).
func ipDe(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}
