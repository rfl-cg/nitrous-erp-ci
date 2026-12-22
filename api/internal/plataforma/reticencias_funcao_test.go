package plataforma

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// TestReticenciasNaFuncaoReal confere a função real assuntoDe() com a expressão do corte (DUP-81), em n−1, n e n+5 runas com acento.
func TestReticenciasNaFuncaoReal(t *testing.T) {
	for _, k := range []int{79, 80, 85} { // limite de 80 runas: Reticencias(…, 80)
		s := "  " + string([]rune(strings.Repeat("ação", k))[:k]) + "  \nsegunda linha"
		want := texto.Reticencias(strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0]), 80)
		if got := assuntoDe(s); got != want {
			t.Errorf("assuntoDe com %d runas = %q, queria %q", k, got, want)
		}
	}
}
