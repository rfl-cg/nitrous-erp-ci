package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
)

// DUP-252: Ok é o par único dos handlers: valor vira corpo; erro vira o mesmo problema que Err monta, sem corpo.
func TestOkValorViraCorpo(t *testing.T) {
	got, err := Ok(context.Background(), []string{"a", "b"}, nil)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got == nil || len(got.Body) != 2 || got.Body[0] != "a" {
		t.Fatalf("corpo = %+v", got)
	}
}

func TestOkErroViraProblemaSemCorpo(t *testing.T) {
	ctx := context.Background()
	causa := apperr.NotFound("pedido")
	got, err := Ok(ctx, 7, causa)
	if got != nil {
		t.Fatalf("com erro não há corpo: %+v", got)
	}
	var se huma.StatusError
	if !errors.As(err, &se) || se.GetStatus() != http.StatusNotFound {
		t.Fatalf("erro = %v, queria um problema 404", err)
	}
	if esperado := Err(ctx, causa); err.Error() != esperado.Error() {
		t.Fatalf("Ok devolveu %q, Err devolve %q", err, esperado)
	}
}
