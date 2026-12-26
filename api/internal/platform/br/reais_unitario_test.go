package br

import (
	"testing"

	"github.com/shopspring/decimal"
)

// UX-20: o valor unitário usa as casas de Configurações › Gerais (mínimo 2, até `casas`); é o espelho de `brlUnit` da web.
func TestReaisUnitario(t *testing.T) {
	casos := []struct {
		valor string
		casas int32
		quer  string
	}{
		{"12.5", 2, "R$ 12,50"},
		{"12.5", 4, "R$ 12,50"},
		{"0.3333", 2, "R$ 0,33"},
		{"0.3333", 4, "R$ 0,3333"},
		{"1234.50005", 4, "R$ 1.234,5001"},
		{"1234.5", 4, "R$ 1.234,50"},
		{"-0.3333", 4, "-R$ 0,3333"},
		{"0.123456789", 10, "R$ 0,12345679"},
		{"7", 0, "R$ 7,00"},
	}
	for _, c := range casos {
		if got := ReaisUnitario(decimal.RequireFromString(c.valor), c.casas); got != c.quer {
			t.Errorf("ReaisUnitario(%s, %d) = %q, quer %q", c.valor, c.casas, got, c.quer)
		}
	}
	// com 2 casas é o mesmo texto do reais comum
	d := decimal.RequireFromString("-1234.567")
	if ReaisUnitario(d, 2) != ReaisSinalAntes(d) {
		t.Errorf("com 2 casas deveria igualar ReaisSinalAntes: %q != %q", ReaisUnitario(d, 2), ReaisSinalAntes(d))
	}
}
