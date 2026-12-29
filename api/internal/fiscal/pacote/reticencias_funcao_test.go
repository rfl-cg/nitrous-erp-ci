package pacote

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// TestReticenciasNaFuncaoReal confere a função real limitar() com a expressão do corte (DUP-81), em n−1, n e n+5 runas com acento.
func TestReticenciasNaFuncaoReal(t *testing.T) {
	for _, n := range []int{200, 300} {
		for _, k := range []int{n - 1, n, n + 5} {
			s := "  " + string([]rune(strings.Repeat("ação", k))[:k]) + " \t"
			if got, want := limitar(s, n), texto.Reticencias(strings.TrimSpace(s), n); got != want {
				t.Errorf("limitar com %d runas (max %d) = %q, queria %q", k, n, got, want)
			}
		}
	}
}
