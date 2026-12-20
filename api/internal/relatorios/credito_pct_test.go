package relatorios

import (
	"testing"

	"github.com/shopspring/decimal"
)

// ROB-119: limite de crédito 0,00 não pode derrubar o relatório «Crédito dos clientes» (Div por zero entra em pânico).
func TestPctDoLimite(t *testing.T) {
	d := func(s string) decimal.Decimal { return decimal.RequireFromString(s) }
	lim := func(s string) *decimal.Decimal { v := d(s); return &v }
	casos := []struct {
		nome    string
		exposto string
		limite  *decimal.Decimal
		quer    string
	}{
		{"dentro do limite", "25", lim("100"), "25.00"},
		{"acima do limite", "150", lim("100"), "150.00"},
		{"no limite", "100", lim("100"), "100.00"},
		{"arredonda a 2 casas", "10", lim("30"), "33.33"},
		{"sem exposição", "0", lim("100"), "0.00"},
		{"limite zero com exposição", "50", lim("0"), "0.00"},
		{"limite zero com 0.00", "50", lim("0.00"), "0.00"},
		{"limite zero sem exposição", "0", lim("0"), "0.00"},
		{"limite negativo com exposição", "50", lim("-10"), "0.00"},
		{"limite negativo sem exposição", "0", lim("-10"), "0.00"},
		{"sem limite", "50", nil, "0.00"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := pctDoLimite(d(c.exposto), c.limite).StringFixed(2); got != c.quer {
				t.Fatalf("pctDoLimite(%s, %v) = %s, quero %s", c.exposto, c.limite, got, c.quer)
			}
		})
	}
}
