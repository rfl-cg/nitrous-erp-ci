package melhoria

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// TestReticenciasNaFuncaoReal confere a função real recortar() com a expressão do corte (DUP-81), em n−1, n e n+5 runas com acento.
func TestReticenciasNaFuncaoReal(t *testing.T) {
	for _, n := range []int{80, 4000} {
		for _, k := range []int{n - 1, n, n + 5} {
			s := string([]rune(strings.Repeat("ação", k))[:k])
			if got, want := recortar(s, n), texto.Reticencias(s, n); got != want {
				t.Errorf("recortar com %d runas (max %d) = %q, queria %q", k, n, got, want)
			}
		}
	}
}
