package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

const descadastroCampo = "List-Unsubscribe"
const descadastroValor = "One-Click"

type BrevoWebhookEvento struct {
	Evento    string `json:"event" maxLength:"64"`
	Email     string `json:"email,omitempty" maxLength:"320"`
	MessageID string `json:"message-id,omitempty"`
	Custom    string `json:"X-Mailin-custom,omitempty"`
	Link      string `json:"link,omitempty"`
	Timestamp int64  `json:"ts_event,omitempty"`
	Epoch     int64  `json:"ts_epoch,omitempty"`
}

func (BrevoWebhookEvento) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	// O provedor também envia metadados de entrega, que não são necessários à supressão.
	schema.AdditionalProperties = true
	return schema
}

type BrevoWebhookIn struct {
	Body json.RawMessage
}

const maxEventosBrevo = 500

type LinkDescadastroEmailIn struct {
	Token string `query:"token" required:"true" maxLength:"86"`
}

type DescadastroEmailIn struct {
	LinkDescadastroEmailIn
	Tipo    string `header:"Content-Type"`
	RawBody []byte `contentType:"multipart/form-data"`
}

func (s *Supressoes) RegistrarHTTP(api huma.API, rastrear ...func(context.Context, BrevoWebhookEvento) (bool, error)) {
	evento := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[BrevoWebhookEvento](), true, "")
	minEventos, maxEventos := 1, maxEventosBrevo

	huma.Register(api, huma.Operation{
		OperationID: "email-brevo-webhook", Method: http.MethodPost, Path: "/publico/email/brevo-webhook",
		Summary: "Receber eventos de entrega da Brevo", Tags: []string{"E-mail da plataforma"},
		Description:  "Envie o segredo compartilhado no cabeçalho Authorization: Bearer <segredo>.",
		MaxBodyBytes: 1 << 20, SkipValidateBody: true, Errors: []int{401, 404, 413, 422, 500},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			"application/json": {Schema: &huma.Schema{OneOf: []*huma.Schema{
				evento, {Type: "array", Items: evento, MinItems: &minEventos, MaxItems: &maxEventos},
			}}},
		}},
		Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			if s.webhook == "" {
				_ = huma.WriteErr(api, ctx, http.StatusNotFound, "Webhook de e-mail indisponível.")
				return
			}
			token, ok := httpapi.BearerDoCabecalho(ctx.Header("Authorization"))
			if !ok || !s.webhookAutorizado(token) {
				_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Credencial do webhook inválida.")
				return
			}
			next(ctx)
		}},
	}, func(ctx context.Context, in *BrevoWebhookIn) (*struct{}, error) {
		eventos, err := lerEventosBrevo(in.Body)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		plataforma := eventos[:0]
		for _, evento := range eventos {
			if evento.Evento == "" || len(evento.Evento) > 64 || len(evento.Email) > 320 || len(evento.MessageID) > 512 || len(evento.Custom) > 2048 {
				return nil, httpapi.Err(ctx, apperr.InvalidMsg("Evento de entrega inválido."))
			}
			marketing := false
			for _, fn := range rastrear {
				tratado, err := fn(ctx, evento)
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				marketing = marketing || tratado
			}
			// Um opt-out de uma campanha não revoga avisos operacionais da plataforma.
			if !marketing || evento.Evento != "unsubscribed" {
				plataforma = append(plataforma, evento)
			}
		}
		return nil, httpapi.Err(ctx, s.registrarEventos(ctx, plataforma))
	})

	huma.Register(api, huma.Operation{
		OperationID: "email-descadastro-confirmacao", Method: http.MethodGet, Path: caminhoDescadastro,
		Summary: "Exibir a confirmação de descadastro de avisos", Tags: []string{"E-mail da plataforma"},
		Errors: []int{404},
		Responses: map[string]*huma.Response{
			"200": {Content: map[string]*huma.MediaType{
				"text/html": {Schema: &huma.Schema{Type: "string"}},
			}},
		},
	}, func(ctx context.Context, in *LinkDescadastroEmailIn) (*httpapi.ArquivoOut, error) {
		if _, err := s.hashDescadastro(in.Token); err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		pagina := fmt.Sprintf(`<!doctype html>
<html lang="pt-BR">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Descadastro de avisos | Nitrous ERP</title></head>
<body><main>
<h1>Descadastro de avisos</h1>
<p>Confirme se você deseja deixar de receber os avisos do Nitrous ERP.</p>
<form method="post" action="?token=%s">
<button name="%s" value="%s">Cancelar recebimento de avisos</button>
</form>
</main></body></html>`, url.QueryEscape(in.Token), descadastroCampo, descadastroValor)
		return &httpapi.ArquivoOut{
			ContentType: "text/html; charset=utf-8", CacheControl: "no-store", ReferrerPolicy: "no-referrer",
			Body: []byte(pagina),
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "email-descadastro", Method: http.MethodPost, Path: caminhoDescadastro,
		Summary: "Descadastrar o destinatário dos avisos da plataforma", Tags: []string{"E-mail da plataforma"},
		MaxBodyBytes: 4096, Errors: []int{404, 422, 500},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			"application/x-www-form-urlencoded": {Schema: &huma.Schema{Type: "string", Format: "binary", Description: "List-Unsubscribe=One-Click"}},
			"multipart/form-data":               {Schema: &huma.Schema{Type: "string", Format: "binary", Description: "Campo List-Unsubscribe com valor One-Click"}},
		}},
	}, func(ctx context.Context, in *DescadastroEmailIn) (*struct{}, error) {
		if !FormularioDescadastro(in.Tipo, in.RawBody) {
			return nil, httpapi.Err(ctx, apperr.Invalid(map[string]string{descadastroCampo: "Confirme o descadastro em um clique."}))
		}
		return nil, httpapi.Err(ctx, s.descadastrar(ctx, in.Token))
	})
}

func lerEventosBrevo(corpo []byte) ([]BrevoWebhookEvento, error) {
	corpo = bytes.TrimSpace(corpo)
	var eventos []BrevoWebhookEvento
	if len(corpo) > 0 {
		switch corpo[0] {
		case '{':
			var evento BrevoWebhookEvento
			if json.Unmarshal(corpo, &evento) == nil {
				return []BrevoWebhookEvento{evento}, nil
			}
		case '[':
			if json.Unmarshal(corpo, &eventos) == nil && len(eventos) >= 1 && len(eventos) <= maxEventosBrevo {
				return eventos, nil
			}
		}
	}
	return nil, apperr.Invalid(map[string]string{"body": "Envie um evento JSON ou um lote com 1 a 500 eventos."})
}

func FormularioDescadastro(contentType string, corpo []byte) bool {
	tipo, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch tipo {
	case "application/x-www-form-urlencoded":
		dados, err := url.ParseQuery(string(corpo))
		return err == nil && dados.Get(descadastroCampo) == descadastroValor
	case "multipart/form-data":
		form, err := multipart.NewReader(bytes.NewReader(corpo), params["boundary"]).ReadForm(int64(len(corpo)))
		if err != nil {
			return false
		}
		defer form.RemoveAll()
		valores := form.Value[descadastroCampo]
		return len(valores) == 1 && valores[0] == descadastroValor
	}
	return false
}
