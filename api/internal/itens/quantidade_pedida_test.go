package itens

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// DUP-121: a quantidade da venda (alternativos com saldo) é lida por num.Texto. Antes, Replace(…, 1) fazia «1.234,5» virar
// «1.234.5» e cair em «Informe uma quantidade maior que zero.»; o resto continua igual.
func TestQuantidadePedida(t *testing.T) {
	const erro = "Informe uma quantidade maior que zero."
	for _, c := range []struct{ in, antes, agora string }{
		{"1.234,56", erro, "1234.56"},
		{"1234.56", "1234.56", "1234.56"},
		{"12,5", "12.5", "12.5"},
		{"10", "10", "10"},
		{"10.5", "10.5", "10.5"},
		{"", "1", "1"},
		{"  ", "1", "1"},
		{"abc", erro, erro},
		{"0", erro, erro},
		{"-2", erro, erro},
		{"1.234.567", erro, erro},
		{"1,234.5", erro, erro}, // milhar em vírgula do inglês: recusado antes e agora
	} {
		got := ""
		d, err := quantidadePedida(c.in)
		if err != nil {
			e, _ := apperr.As(err)
			got = e.Fields["quantidade"]
		} else {
			got = d.String()
		}
		if got != c.agora {
			t.Errorf("quantidadePedida(%q) = %q, quero %q (antes: %q)", c.in, got, c.agora, c.antes)
		}
	}
}
