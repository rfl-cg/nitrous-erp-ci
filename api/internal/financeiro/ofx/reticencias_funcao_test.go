package ofx

import (
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/texto"
)

// TestReticenciasNaFuncaoReal confere a função real valor() com a expressão do corte do erro (DUP-81): 20 runas e o «…».
// O corte só é alcançado acima de 40 bytes (a guarda de valor()); com «ç» (2 bytes) isso começa em 21 runas.
func TestReticenciasNaFuncaoReal(t *testing.T) {
	for _, k := range []int{20, 21, 25} {
		s := strings.Repeat("ç", k)
		if len(s) <= 40 {
			continue
		}
		_, err := valor(s)
		want := fmt.Sprintf("Valor inválido no extrato: %q.", texto.Reticencias(s, 21))
		if err == nil || err.Error() != want {
			t.Errorf("valor com %d runas: erro %v, queria %q", k, err, want)
		}
	}
}
