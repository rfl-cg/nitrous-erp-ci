package relatorios

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// TestReticenciasNaFuncaoReal confere a função real abreviar() com a expressão do corte (DUP-81), em n−1, n e n+5 runas com acento.
func TestReticenciasNaFuncaoReal(t *testing.T) {
	for _, k := range []int{12, 13, 18} { // limite de 12 runas: Reticencias(…, 13)
		s := string([]rune(strings.Repeat("ação", k))[:k])
		if got, want := abreviar(s), texto.Reticencias(s, 13); got != want {
			t.Errorf("abreviar com %d runas = %q, queria %q", k, got, want)
		}
	}
}
