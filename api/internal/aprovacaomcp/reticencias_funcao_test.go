package aprovacaomcp

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	pt "nitrous/api/internal/platform/texto"
)

// TestReticenciasNaFuncaoReal confere a função real texto() com a expressão do corte (DUP-81), em n−1, n e n+5 runas com acento.
func TestReticenciasNaFuncaoReal(t *testing.T) {
	const n = maxValor + 1
	for _, k := range []int{n - 1, n, n + 5} {
		s := string([]rune(strings.Repeat("ação", k))[:k])
		want := pt.Reticencias(apperr.LimpaControle(s), n)
		if got := texto(s); got != want {
			t.Errorf("texto com %d runas = %q, queria %q", k, got, want)
		}
	}
}
