package num

import (
	"testing"

	"github.com/shopspring/decimal"
)

// DUP-71: as cópias de s2 (fiscal/notas, fiscal/notasservico e itens) viraram S2 (StringFixed(2)). fiscal/notas fazia
// Round(2).StringFixed(2). Este teste prova que as duas formas dão o mesmo texto no meio da casa do 5 e nos negativos.
func TestS2_RoundDoisIgualStringFixed(t *testing.T) {
	casos := map[string]string{
		"0":           "0.00",
		"0.004":       "0.00",
		"0.005":       "0.01",
		"1.005":       "1.01",
		"2.675":       "2.68",
		"10.125":      "10.13",
		"-0.004":      "0.00",
		"-0.005":      "-0.01",
		"-1.005":      "-1.01",
		"-2.675":      "-2.68",
		"1234567.895": "1234567.90",
	}
	for in, want := range casos {
		d := decimal.RequireFromString(in)
		a, b := d.Round(2).StringFixed(2), d.StringFixed(2)
		if a != b || a != S2(d) {
			t.Errorf("S2(%s): Round(2).StringFixed(2)=%q, StringFixed(2)=%q, S2=%q", in, a, b, S2(d))
		}
		if a != want {
			t.Errorf("S2(%s)=%q, esperava %q", in, a, want)
		}
	}
	// Varredura: todo valor com 3 casas que termina em 5, de -20,000 a 20,000 (o caso em que o arredondamento decide).
	for k := int64(-20000); k <= 20000; k++ {
		if k%10 != 5 && k%10 != -5 {
			continue
		}
		d := decimal.New(k, -3)
		if a, b := d.Round(2).StringFixed(2), d.StringFixed(2); a != b {
			t.Fatalf("divergem em %s: %q x %q", d, a, b)
		}
	}
}
