package perms

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

func TestParseLojaFiltro(t *testing.T) {
	id := uuid.New()
	ok := []struct {
		in   string
		want uuid.UUID
	}{
		{"", uuid.Nil},
		{"   ", uuid.Nil},
		{id.String(), id},
		{" " + id.String() + " ", id},
	}
	for _, c := range ok {
		got, err := ParseLojaFiltro(c.in)
		if err != nil || got != c.want {
			t.Errorf("ParseLojaFiltro(%q) = %v, %v; quer %v", c.in, got, err, c.want)
		}
	}
	// texto que não é id nunca vale como «loja ativa»: 422 em loja_id (inclusive «todas», tratado antes por FiltroLojas)
	for _, in := range []string{"abc", "todas", "geral", id.String()[:35], id.String() + "x", "null", "0"} {
		got, err := ParseLojaFiltro(in)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.KindInvalid || e.Fields["loja_id"] != "Informe o id da loja." || got != uuid.Nil {
			t.Errorf("ParseLojaFiltro(%q) = %v, %v; quer 422 em loja_id", in, got, err)
		}
	}
}
