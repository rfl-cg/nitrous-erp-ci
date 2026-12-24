package estoque

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// DUP-121: o custo da reavaliação é lido por num.Texto. Antes, «1.234,56» virava «1.234.56» e caía em «Informe o novo
// custo.»; o resto continua igual.
func TestNovoCusto(t *testing.T) {
	const erro = "Informe o novo custo."
	for _, c := range []struct{ in, antes, agora string }{
		{"1.234,56", erro, "1234.56"},
		{"1234.56", "1234.56", "1234.56"},
		{" 12,5 ", "12.5", "12.5"},
		{"10", "10", "10"},
		{"0", "0", "0"},
		{"", erro, erro},
		{"abc", erro, erro},
		{"1,234.56", erro, erro},
	} {
		got := ""
		if d, err := novoCusto(c.in); err != nil {
			e, _ := apperr.As(err)
			got = e.Fields["custo"]
		} else {
			got = d.String()
		}
		if got != c.agora {
			t.Errorf("novoCusto(%q) = %q, quero %q (antes: %q)", c.in, got, c.agora, c.antes)
		}
	}
}
