package br_test

import (
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// As duas `qtd` que o DUP-91 juntou em br.Quantidade, como referência da regra 11.
func qtdConversaAntiga(s string) string { return br.Virgula(num.DecOuZero(s).String()) }

func qtdNotificacoesAntiga(s string) string {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return s
	}
	return br.Virgula(d.String())
}

func TestQuantidade(t *testing.T) {
	// Texto do banco (numeric::text) e de decimal.String(): a saída é a mesma das duas cópias antigas.
	for _, c := range []struct{ in, want string }{
		{"3.000", "3"},
		{"2.500", "2,5"},
		{"12.0000", "12"},
		{"0.5000", "0,5"},
		{"-1.2300", "-1,23"},
		{"0.0000", "0"},
		{"100", "100"},
		{"100.0000", "100"},
		{"10", "10"},
		{"1234.5", "1234,5"},
	} {
		got := br.Quantidade(c.in)
		if got != c.want {
			t.Errorf("Quantidade(%q) = %q, quer %q", c.in, got, c.want)
		}
		if a, b := qtdConversaAntiga(c.in), qtdNotificacoesAntiga(c.in); a != got || b != got {
			t.Errorf("Quantidade(%q) = %q, as cópias antigas davam %q (conversa) e %q (notificações)", c.in, got, a, b)
		}
	}
	// Texto inválido volta igual (como na cópia das notificações; a da conversa devolvia «0», mas a entrada dela vem sempre do
	// banco ou de decimal.String()).
	for _, s := range []string{"", "abc", "1,5"} {
		if got := br.Quantidade(s); got != s {
			t.Errorf("Quantidade(%q) = %q, quer o texto igual", s, got)
		}
		if got := qtdNotificacoesAntiga(s); got != s {
			t.Errorf("referência das notificações mudou para %q: %q", s, got)
		}
	}
}
