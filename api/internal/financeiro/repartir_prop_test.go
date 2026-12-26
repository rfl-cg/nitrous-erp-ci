package financeiro

import (
	"math/rand"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// RAT-01: repartir (rateio do lançamento por plano/centro) trunca cada parte e a última leva o resto. É a terceira regra
// do projeto; gravarRateio e reescalarRateio só a chamam.
func TestRepartir_Propriedades(t *testing.T) {
	r := rand.New(rand.NewSource(20261203))
	for i := 0; i < 5000; i++ {
		pesos := num.RandPesos(r, 10)
		somaPesos := decimal.Zero
		for _, p := range pesos {
			somaPesos = somaPesos.Add(p)
		}
		total := num.RandTotal(r, false)
		out := repartir(total, pesos)
		if len(out) != len(pesos) {
			t.Fatalf("caso %d: tamanho", i)
		}
		soma := decimal.Zero
		for j, v := range out {
			if v.IsNegative() {
				t.Fatalf("caso %d: parte negativa %s", i, v)
			}
			if !somaPesos.IsPositive() && j < len(out)-1 && !v.IsZero() {
				t.Fatalf("caso %d: pesos zerados, só a última recebe", i)
			}
			soma = soma.Add(v)
		}
		if !soma.Equal(total) {
			t.Fatalf("caso %d: soma %s != total %s", i, soma, total)
		}
	}
	if got := repartir(decimal.NewFromInt(9), nil); len(got) != 0 {
		t.Fatalf("sem pesos: %v", got)
	}
}
