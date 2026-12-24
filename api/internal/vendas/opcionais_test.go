package vendas

import (
	"testing"

	"github.com/shopspring/decimal"
)

func decs(ss ...string) []decimal.Decimal {
	out := make([]decimal.Decimal, len(ss))
	for i, s := range ss {
		out[i] = decimal.RequireFromString(s)
	}
	return out
}

func somaDecs(v []decimal.Decimal) decimal.Decimal {
	t := decimal.Zero
	for _, x := range v {
		t = t.Add(x)
	}
	return t
}

// ORC-03: nenhuma parcela fica com valor <= 0 e a soma sempre fecha com o total.
func TestPlanoParcelas(t *testing.T) {
	casos := []struct {
		nome         string
		antes        []decimal.Decimal
		total        string
		esperadoSoma string
		positivas    int
	}{
		{"proporcional com resto na última", decs("6.67", "6.67", "6.66"), "70.00", "70.00", 3},
		{"total zero: nenhuma positiva", decs("10", "10"), "0", "0", 0},
		{"total minúsculo funde na primeira", decs("10", "10", "10"), "0.01", "0.01", 1},
		{"parcela zerada recebe o total", decs("0"), "50.00", "50.00", 1},
		{"parcela zerada no meio é ignorada", decs("10", "0", "10"), "30.00", "30.00", 2},
	}
	for _, c := range casos {
		got := planoParcelas(c.antes, decimal.RequireFromString(c.total))
		if !somaDecs(got).Equal(decimal.RequireFromString(c.esperadoSoma)) {
			t.Errorf("%s: soma %s, esperado %s (%v)", c.nome, somaDecs(got), c.esperadoSoma, got)
		}
		n := 0
		for _, v := range got {
			if v.IsNegative() {
				t.Errorf("%s: parcela negativa %v", c.nome, got)
			}
			if v.IsPositive() {
				n++
			}
		}
		if n != c.positivas {
			t.Errorf("%s: %d parcelas positivas, esperado %d (%v)", c.nome, n, c.positivas, got)
		}
	}
}
