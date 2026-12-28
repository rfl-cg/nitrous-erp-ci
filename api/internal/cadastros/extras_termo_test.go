package cadastros

import "testing"

// O que se digita no filtro de um campo personalizado vai ao formato guardado, lido em português.
func TestTermoExtra(t *testing.T) {
	for _, c := range []struct{ tipo, digitado, quer string }{
		{"numero", "1.000", "1000"},
		{"numero", "1.234.567", "1234567"},
		{"numero", "1.000,50", "1000.5"},
		{"numero", "1.5", "1.5"},
		{"numero", "1,5", "1.5"},
		{"numero", "1,125", "1.125"},
		{"numero", "abc", "abc"},
		{"cnpj", "12.345.678/0001-90", "12345678000190"},
		{"cnpj", "./-", "./-"}, // só pontuação não vira vazio, que acharia tudo
		{"cpf", ".-", ".-"},
		{"sim_nao", "nao", "Não"},
		{"data", "31/12/2026", "2026-12-31"},
		{"texto", " a ", "a"},
	} {
		if got := termoExtra(c.tipo, c.digitado); got != c.quer {
			t.Errorf("termoExtra(%q, %q) = %q, quer %q", c.tipo, c.digitado, got, c.quer)
		}
	}
}
