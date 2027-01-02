package relatorios

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestComparacao(t *testing.T) {
	casos := []struct{ nome, modo, de, ate, de2, ate2 string }{
		{"anterior", "anterior", "2026-11-01", "2026-11-30", "2026-10-02", "2026-10-31"},
		{"ano passado", "ano_passado", "2028-02-29", "2028-03-10", "2027-02-28", "2027-03-10"},
		{"só de", "anterior", "2026-11-01", "", "", ""},
		{"só ate", "ano_passado", "", "2026-11-30", "", ""},
		{"invertido", "anterior", "2026-11-30", "2026-11-01", "", ""},
		{"invertido ano", "ano_passado", "2026-11-30", "2026-11-01", "", ""},
		{"inválido", "anterior", "x", "2026-11-01", "", ""},
		{"nenhum", "nenhum", "2026-11-01", "2026-11-30", "", ""},
	}
	for _, c := range casos {
		if de, ate := Comparacao(c.modo, c.de, c.ate); de != c.de2 || ate != c.ate2 {
			t.Errorf("%s: %q..%q, esperava %q..%q", c.nome, de, ate, c.de2, c.ate2)
		}
	}
}

func TestVariacaoPct(t *testing.T) {
	d := decimal.RequireFromString
	casos := []struct{ v, a, esperado string }{
		{"50", "25", "100.0"}, {"10", "40", "-75.0"}, {"-5", "10", "-150.0"}, {"5", "0", ""}, {"9.999", "10", "0.0"}, {"-3", "-10", "70.0"},
	}
	for _, c := range casos {
		if got := VariacaoPct(d(c.v), d(c.a)); got != c.esperado {
			t.Errorf("VariacaoPct(%s,%s) = %q, esperava %q", c.v, c.a, got, c.esperado)
		}
	}
}
