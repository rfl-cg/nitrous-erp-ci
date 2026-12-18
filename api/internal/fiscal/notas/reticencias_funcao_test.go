package notas

import (
	"errors"
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// TestReticenciasValorCurto confere a função real valorCurto() com a expressão do corte (DUP-81), em n−1, n e n+5 runas com acento.
func TestReticenciasValorCurto(t *testing.T) {
	for _, k := range []int{60, 61, 66} { // limite de 60 runas: Reticencias(…, 61)
		s := "  " + string([]rune(strings.Repeat("ação", k))[:k]) + " \t"
		want := "«" + texto.Reticencias(strings.TrimSpace(s), 61) + "»"
		if got := valorCurto(s); got != want {
			t.Errorf("valorCurto com %d runas = %q, queria %q", k, got, want)
		}
	}
}

// TestReticenciasTextoErro confere a função real textoErro() com a expressão do corte (DUP-81): 200 runas e o «…».
func TestReticenciasTextoErro(t *testing.T) {
	for _, k := range []int{200, 201, 206} {
		msg := string([]rune(strings.Repeat("ação", k))[:k])
		want := texto.Reticencias(msg, 201)
		if got := textoErro(errors.New(msg)); got != want {
			t.Errorf("textoErro com %d runas = %q, queria %q", k, got, want)
		}
	}
}
