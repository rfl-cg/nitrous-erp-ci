package num

import (
	"math/rand"
	"testing"

	"github.com/shopspring/decimal"
)

// RAT-01: propriedades do rateio por acumulado (sem teto fecha o total; com teto nunca passa dele nem do total).
func TestRatearAcumulado_Propriedades(t *testing.T) {
	r := rand.New(rand.NewSource(20261203))
	for i := 0; i < 5000; i++ {
		pesos := RandPesos(r, 12)
		soma := decimal.Zero
		for _, p := range pesos {
			soma = soma.Add(p)
		}
		total := RandTotal(r, false)
		out := RatearAcumulado(total, pesos, nil)
		feito := decimal.Zero
		for _, v := range out {
			if v.IsNegative() || !v.Round(2).Equal(v) {
				t.Fatalf("caso %d: parte inválida %s", i, v)
			}
			feito = feito.Add(v)
		}
		if soma.IsPositive() && !feito.Equal(total) {
			t.Fatalf("caso %d: soma %s != total %s", i, feito, total)
		}
		if !soma.IsPositive() && !feito.IsZero() {
			t.Fatalf("caso %d: sem pesos não distribui: %s", i, feito)
		}
		// com teto: cada parte respeita o teto e a soma não passa do total
		tetos := make([]decimal.Decimal, len(pesos))
		for j := range tetos {
			tetos[j] = decimal.New(int64(r.Intn(5000)), -2)
		}
		capado := RatearAcumulado(total, pesos, tetos)
		feito = decimal.Zero
		for j, v := range capado {
			if v.IsNegative() || v.GreaterThan(tetos[j]) {
				t.Fatalf("caso %d: parte %s fora do teto %s", i, v, tetos[j])
			}
			feito = feito.Add(v)
		}
		if feito.GreaterThan(total) {
			t.Fatalf("caso %d: com teto passou do total: %s > %s", i, feito, total)
		}
	}
}

func TestRatearAcumulado_Bordas(t *testing.T) {
	d := decimal.RequireFromString
	got := RatearAcumulado(d("10"), []decimal.Decimal{d("1"), d("1"), d("1")}, nil)
	if !got[0].Equal(d("3.33")) || !got[1].Equal(d("3.34")) || !got[2].Equal(d("3.33")) {
		t.Fatalf("empate: %v", got)
	}
	got = RatearAcumulado(d("6.80"), []decimal.Decimal{d("15.60"), d("31.20")}, nil)
	if !got[0].Equal(d("2.27")) || !got[1].Equal(d("4.53")) {
		t.Fatalf("combo: %v", got)
	}
	got = RatearAcumulado(d("10"), []decimal.Decimal{d("1"), d("1")}, []decimal.Decimal{d("2"), d("100")})
	if !got[0].Equal(d("2")) || !got[1].Equal(d("8")) {
		t.Fatalf("teto: %v", got)
	}
}
