package itens

import (
	"nitrous/api/internal/platform/num"
	"testing"
)

func TestPrecosDaListaDescartaMapaParcial(t *testing.T) {
	p := precosDaLista(t.Context(), []byte(`{"a":"10","b":[]}`), num.Precisao{})
	if p == nil || len(p) != 0 {
		t.Fatalf("preços parciais: %v", p)
	}
}
