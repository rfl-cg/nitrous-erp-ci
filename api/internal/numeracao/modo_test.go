package numeracao

import "testing"

func TestModoValido(t *testing.T) {
	for _, m := range []string{ModoLoja, ModoUnico, ModoCNPJ} {
		if !ModoValido(m) {
			t.Errorf("ModoValido(%q) = false", m)
		}
	}
	for _, m := range []string{"", "LOJA", " loja", "global", "cnpj ", "unico\n"} {
		if ModoValido(m) {
			t.Errorf("ModoValido(%q) = true", m)
		}
	}
}
