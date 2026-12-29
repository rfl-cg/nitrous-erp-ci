package mensageria

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// Rotas do webhook do WhatsApp oficial; a regra (assinatura, empresa dona do número, gravação) está em meta_webhook.go.

const maxCorpoWebhookOficial = 1 << 20

type entradaVerificacao struct {
	Modo    string `query:"hub.mode"`
	Token   string `query:"hub.verify_token"`
	Desafio string `query:"hub.challenge"`
	PID     string `query:"pid" doc:"phone_number_id da conta (incluído no endereço cadastrado na Meta)"`
}

type entradaAvisoOficial struct {
	Assinatura string `header:"X-Hub-Signature-256" doc:"sha256=<HMAC-SHA256 do corpo com o segredo do aplicativo>"`
	RawBody    []byte `contentType:"application/json"`
}

// RegisterWebhookOficial publica as duas rotas da Meta (GET: verificação do webhook; POST: avisos). Só quando o transporte está ligado.
func (s *Service) RegisterWebhookOficial(api huma.API) {
	tag := []string{"WhatsApp da plataforma"}
	huma.Register(api, huma.Operation{OperationID: "whatsapp-oficial-verificar", Method: http.MethodGet, Path: CaminhoWebhookOficial,
		Summary: "Verificar o webhook do WhatsApp oficial (Meta)", Tags: tag, Errors: []int{403},
		Description: "Chamado apenas pela Meta, ao cadastrar o webhook: devolve o hub.challenge quando o verify token confere com o da conexão da empresa (pid)."},
		func(ctx context.Context, in *entradaVerificacao) (*struct {
			ContentType string `header:"Content-Type"`
			Body        []byte
		}, error) {
			d, ok := s.VerificarWebhookOficial(ctx, in.PID, in.Modo, in.Token, in.Desafio)
			if !ok {
				return nil, huma.Error403Forbidden("Verificação recusada.")
			}
			return &struct {
				ContentType string `header:"Content-Type"`
				Body        []byte
			}{"text/plain; charset=utf-8", []byte(d)}, nil
		})
	huma.Register(api, huma.Operation{OperationID: "whatsapp-oficial-avisos", Method: http.MethodPost, Path: CaminhoWebhookOficial,
		Summary: "Receber mensagens e recibos do WhatsApp oficial (Meta)", Tags: tag, Errors: []int{401, 404, 413},
		Description:  "Chamado apenas pela Meta. O corpo é assinado em X-Hub-Signature-256 (HMAC-SHA256 com o segredo do aplicativo da empresa); a empresa é identificada pelo phone_number_id. Responde 200.",
		MaxBodyBytes: maxCorpoWebhookOficial, SkipValidateBody: true, DefaultStatus: http.StatusOK,
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object"}}}}},
		func(ctx context.Context, in *entradaAvisoOficial) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ReceberOficial(ctx, in.RawBody, in.Assinatura))
		})
}
