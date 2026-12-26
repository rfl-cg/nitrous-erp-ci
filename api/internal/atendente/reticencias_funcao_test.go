package atendente

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// TestReticenciasNaFuncaoReal confere a função real limpa() com a expressão do corte (DUP-81), em n−1, n e n+5 runas com acento.
func TestReticenciasNaFuncaoReal(t *testing.T) {
	for _, k := range []int{200, 201, 206} { // limite de 200 runas: Reticencias(…, 201)
		s := "\t" + string([]rune(strings.Repeat("ação", k))[:k]) + "\nlinha 2"
		want := texto.Reticencias(texto.UmaLinha(s), 201)
		if got := limpa(s); got != want {
			t.Errorf("limpa com %d runas = %q, queria %q", k, got, want)
		}
	}
}
