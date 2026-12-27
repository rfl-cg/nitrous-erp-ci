package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
)

// IA-V2-05b: o kamal-proxy (v0.9.2) só deixa de segurar a resposta quando o Content-Type, cortado no «;», é exatamente
// «text/event-stream»; o nginx do host usa o X-Accel-Buffering. Mudar estes cabeçalhos volta a segurar o fluxo em produção.
func TestSSECabecalhosDoProxy(t *testing.T) {
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{OperationID: "fluxo", Method: http.MethodGet, Path: "/fluxo"},
		func(context.Context, *struct{}) (*huma.StreamResponse, error) {
			return &huma.StreamResponse{Body: func(c huma.Context) { _ = IniciarSSE(c).Enviar("fim", 1) }}, nil
		})
	r := api.Get("/fluxo")
	for k, v := range map[string]string{"Content-Type": "text/event-stream", "Cache-Control": "no-cache, no-transform", "X-Accel-Buffering": "no"} {
		if got := r.Header().Get(k); got != v {
			t.Errorf("%s = %q, esperado %q", k, got, v)
		}
	}
	if !r.Flushed || r.Body.String() != "event: fim\ndata: 1\n\n" {
		t.Errorf("o evento deve sair com flush: flushed=%v corpo=%q", r.Flushed, r.Body.String())
	}
}
