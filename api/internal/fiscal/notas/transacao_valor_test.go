package notas

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// DUP-121: o valor digitado da transação de pagamento é lido por num.Texto. Antes, «1.234,56» virava «1.234.56» e caía em
// «Informe um valor maior que zero.»; o resto continua igual.
func TestValorTransacao(t *testing.T) {
	const erro = "Informe um valor maior que zero."
	for _, c := range []struct {
		in, antes, agora string // valor lido ("" = sem valor) ou erro
	}{
		{"1.234,56", erro, "1234.56"},
		{"1234.56", "1234.56", "1234.56"},
		{"1234,56", "1234.56", "1234.56"},
		{"12,5", "12.5", "12.5"},
		{"10", "10", "10"},
		{"10.5", "10.5", "10.5"},
		{"", "", ""},
		{"abc", erro, erro},
		{"0", erro, erro},
		{"-5", erro, erro},
		{"1.234.567", erro, erro},
		{"1,234.56", erro, erro}, // milhar em vírgula do inglês: recusado antes e agora
	} {
		f := apperr.Fields{}
		got := ""
		if d := valorTransacao(f, c.in); d != nil {
			got = d.String()
		}
		if f["valor"] != "" {
			got = f["valor"]
		}
		if got != c.agora {
			t.Errorf("valorTransacao(%q) = %q, quero %q (antes: %q)", c.in, got, c.agora, c.antes)
		}
	}
}
