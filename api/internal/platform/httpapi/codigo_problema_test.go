package httpapi

import (
	"context"
	"errors"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
)

// ROB-64: o código da regra (apperr.Error.Code) vira o `type` do Problem (`/problemas/<código>`) no 409 e no 422, com a mesma
// frase e os mesmos campos de antes; sem código, o `type` continua vazio.
func TestErrCodigoDaRegraViraTypeDoProblem(t *testing.T) {
	campos := map[string]string{"codigo_gerente": "Código de gerente inválido."}
	casos := []struct {
		nome   string
		err    error
		status int
		tipo   string
		detail string
	}{
		{"limite de crédito (409)", apperr.ConflictCode(apperr.CodigoLimiteCredito, "O cliente passa do limite de crédito (R$ 200.00)."), 409, "/problemas/limite-credito", "O cliente passa do limite de crédito (R$ 200.00)."},
		{"abaixo do custo (422)", apperr.InvalidCode(apperr.CodigoAbaixoCusto, campos), 422, "/problemas/abaixo-custo", "Alguns campos precisam de correção."},
		{"código de gerente (422)", apperr.InvalidCode(apperr.CodigoGerenteExigido, campos), 422, "/problemas/codigo-gerente-exigido", "Alguns campos precisam de correção."},
		{"429 com código", &apperr.Error{Code: apperr.CodigoGerenteExigido, Kind: apperr.KindTooManyRequests, Msg: "Muitas tentativas.", Retry: 1e9}, 429, "/problemas/codigo-gerente-exigido", "Muitas tentativas."},
		{"429 sem código", apperr.TooManyRequests("Muitas tentativas.", 1e9), 429, "", "Muitas tentativas."},
		{"422 sem código", apperr.Invalid(campos), 422, "", "Alguns campos precisam de correção."},
		{"409 sem código", apperr.Conflict("conflito"), 409, "", "conflito"},
	}
	for _, c := range casos {
		var m *huma.ErrorModel
		if !errors.As(Err(context.Background(), c.err), &m) {
			t.Fatalf("%s: não é um ErrorModel", c.nome)
		}
		if m.Status != c.status || m.Type != c.tipo || m.Detail != c.detail {
			t.Errorf("%s: status %d, type %q, detail %q", c.nome, m.Status, m.Type, m.Detail)
		}
		if c.status == 422 && (len(m.Errors) != 1 || m.Errors[0].Location != "body.codigo_gerente") {
			t.Errorf("%s: os campos mudaram: %v", c.nome, m.Errors)
		}
	}
}
