package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
)

// ROB-02: falha de infraestrutura é 503 com Retry-After, no mesmo formato do 429.
func TestErrIndisponivelVira503ComRetryAfter(t *testing.T) {
	err := Err(context.Background(), apperr.Indisponivel("Serviço indisponível.", 7*time.Second))
	var m *huma.ErrorModel
	if !errors.As(err, &m) || m.Status != http.StatusServiceUnavailable {
		t.Fatalf("esperava 503, veio %#v", err)
	}
	h, ok := err.(huma.HeadersError)
	if !ok || h.GetHeaders().Get("Retry-After") != "7" {
		t.Fatalf("Retry-After ausente ou errado: %#v", err)
	}
}
