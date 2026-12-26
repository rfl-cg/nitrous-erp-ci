package canais

import "testing"

// DUP-121: o atributo numérico do anúncio é lido por num.Texto e sai com ponto decimal e as casas digitadas, como antes.
func TestNumeroAtributo(t *testing.T) {
	for _, c := range []struct {
		in, quer string
		ok       bool
	}{
		{"10,50", "10.50", true}, {"10.5", "10.5", true}, {"10", "10", true}, {"-2,5", "-2.5", true},
		{"1.234,56", "1234.56", true}, // antes «1.234.56», recusado
		{"abc", "abc", false}, {"", "", false}, {"1,2,3", "1.2.3", false},
	} {
		if got, ok := numeroAtributo(c.in); got != c.quer || ok != c.ok {
			t.Errorf("numeroAtributo(%q) = %q %v, quero %q %v", c.in, got, ok, c.quer, c.ok)
		}
	}
}
