package iaresumo

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// TestReticenciasNaFuncaoReal confere a função real limpa() com a expressão do corte (DUP-81), em n−1, n e n+5 runas com acento.
func TestReticenciasNaFuncaoReal(t *testing.T) {
	for _, n := range []int{10, 60} {
		for _, k := range []int{n - 1, n, n + 5} {
			s := "\t" + string([]rune(strings.Repeat("ação", k))[:k]) + "\nlinha 2"
			if got, want := limpa(s, n), texto.Reticencias(texto.UmaLinha(s), n); got != want {
				t.Errorf("limpa com %d runas (max %d) = %q, queria %q", k, n, got, want)
			}
		}
	}
}
