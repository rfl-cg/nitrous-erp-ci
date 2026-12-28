package cobranca

import (
	"strings"
	"testing"
)

// TestTextosDaCobrancaContamCaracteres: o motivo da saída e a observação do contato têm 300 caracteres (ROB-118), como o
// `maxLength` do schema; 300 «ã» (600 bytes) cabem e 301 não.
func TestTextosDaCobrancaContamCaracteres(t *testing.T) {
	for _, c := range []struct {
		nome  string
		texto string
		passa bool
	}{
		{"acentuado no limite", strings.Repeat("ã", maxTextoCobranca), false},
		{"acentuado +1", strings.Repeat("ã", maxTextoCobranca+1), true},
		{"ASCII no limite", strings.Repeat("a", maxTextoCobranca), false},
		{"ASCII +1", strings.Repeat("a", maxTextoCobranca+1), true},
		{"vazio", "", false},
	} {
		if got := passaDeCaracteres(c.texto, maxTextoCobranca); got != c.passa {
			t.Errorf("%s: passaDeCaracteres = %v, quer %v", c.nome, got, c.passa)
		}
	}
}
