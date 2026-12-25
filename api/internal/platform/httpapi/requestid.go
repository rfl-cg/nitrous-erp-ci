package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/reqid"
)

// CabecalhoRequestID é o cabeçalho do id da requisição (o nome mora em reqid).
const CabecalhoRequestID = reqid.Cabecalho

// RequestID é o middleware do id da requisição (veja reqid.Middleware).
var RequestID = reqid.Middleware

// RequestIDDe devolve o id da requisição do contexto ("" fora de uma requisição).
func RequestIDDe(ctx context.Context) string { return reqid.De(ctx) }

// problemaComID acrescenta o campo extensível request_id (RFC 9457) a um problema 5xx ou 429.
type problemaComID struct {
	*huma.ErrorModel
	RequestID string `json:"request_id"`
}

// comRequestID devolve o problema com o request_id quando a falha é do servidor (5xx) ou de limite (429).
func comRequestID(ctx context.Context, e *huma.ErrorModel) any {
	if e.Status < 500 && e.Status != http.StatusTooManyRequests {
		return e
	}
	id := RequestIDDe(ctx)
	if id == "" {
		return e
	}
	return &problemaComID{ErrorModel: e, RequestID: id}
}

// declararRequestID documenta no OpenAPI o cabeçalho X-Request-Id de toda resposta e o campo request_id do problema.
func declararRequestID(cfg *huma.Config) {
	cabecalho := &huma.Param{Description: "Id da requisição (o mesmo do log). Informe o id ao falar com o suporte.", Schema: &huma.Schema{Type: "string"}}
	cfg.OnAddOperation = append(cfg.OnAddOperation, func(oapi *huma.OpenAPI, op *huma.Operation) {
		for _, resp := range op.Responses {
			if resp.Headers == nil {
				resp.Headers = map[string]*huma.Param{}
			}
			resp.Headers[CabecalhoRequestID] = cabecalho
		}
		if m := oapi.Components.Schemas.Map(); m["ErrorModel"] != nil && m["ErrorModel"].Properties[reqid.Campo] == nil {
			m["ErrorModel"].Properties[reqid.Campo] = &huma.Schema{Type: "string", Description: "Id da requisição, presente só nos erros 5xx e 429. Informe-o ao falar com o suporte."}
		}
	})
}
