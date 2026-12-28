package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
)

// TokenLink põe o limite de tamanho do token público (8 a 64) no esquema: fora dele, o Huma responde 422 antes do handler.
// Rota de teste com o mesmo molde das rotas reais (struct que embute TokenLink).
func TestTokenLinkValidaTamanhoComo422(t *testing.T) {
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{OperationID: "token-link", Method: http.MethodGet, Path: "/publico/{token}"},
		func(ctx context.Context, in *struct{ TokenLink }) (*struct{}, error) { return &struct{}{}, nil })

	casos := map[string]int{
		strings.Repeat("a", 7):  http.StatusUnprocessableEntity,
		strings.Repeat("a", 8):  http.StatusNoContent,
		strings.Repeat("a", 64): http.StatusNoContent,
		strings.Repeat("a", 65): http.StatusUnprocessableEntity,
	}
	for token, quer := range casos {
		if w := api.Get("/publico/" + token); w.Code != quer {
			t.Errorf("token de %d caracteres: %d, queria %d", len(token), w.Code, quer)
		}
	}
}
