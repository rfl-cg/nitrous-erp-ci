package relatorios

import (
	"math/rand"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// RAT-01: «arredondamento por acumulado» (conta_venda.ratear). Regra DIFERENTE de fiscal/notas.ratear («maiores frações»):
// aqui sem pesos o último leva o total, e o centavo do resto cai onde o acumulado cruza o arredondamento. Não unificar
// (muda valores gravados; veja PENDENCIAS.md).
func TestRatearAcumulado_Propriedades(t *testing.T) {
	r := rand.New(rand.NewSource(20261203))
	for i := 0; i < 5000; i++ {
		pesos := num.RandPesos(r, 12)
		somaPesos := decimal.Zero
		for _, p := range pesos {
			somaPesos = somaPesos.Add(p)
		}
		total := num.RandTotal(r, true)
		out := ratear(total, pesos)
		if len(out) != len(pesos) {
			t.Fatalf("caso %d: tamanho %d", i, len(out))
		}
		soma := decimal.Zero
		for j, v := range out {
			if v.IsNegative() && !total.IsNegative() {
				t.Fatalf("caso %d: parte negativa %s com total %s", i, v, total)
			}
			if !v.Round(2).Equal(v) {
				t.Fatalf("caso %d: mais de 2 casas: %s", i, v)
			}
			if !somaPesos.IsPositive() && j < len(out)-1 && !v.IsZero() {
				t.Fatalf("caso %d: sem pesos, só o último recebe", i)
			}
			soma = soma.Add(v)
		}
		if !soma.Equal(total) {
			t.Fatalf("caso %d: soma %s != total %s", i, soma, total)
		}
	}
}

func TestRatearAcumulado_Bordas(t *testing.T) {
	d := decimal.RequireFromString
	if got := ratear(d("5"), nil); len(got) != 0 {
		t.Fatalf("sem pesos: %v", got)
	}
	// Total negativo fecha exatamente (diferente da outra regra, que devolve zeros).
	got := ratear(d("-10"), []decimal.Decimal{d("1"), d("1"), d("1")})
	if s := got[0].Add(got[1]).Add(got[2]); !s.Equal(d("-10")) {
		t.Fatalf("total negativo: %v", got)
	}
	// Ponto onde as duas regras divergem: aqui o centavo extra vai para o segundo.
	got = ratear(d("10"), []decimal.Decimal{d("1"), d("1"), d("1")})
	if !got[0].Equal(d("3.33")) || !got[1].Equal(d("3.34")) || !got[2].Equal(d("3.33")) {
		t.Fatalf("empate: %v", got)
	}
	// Pesos zerados: o último leva o total.
	got = ratear(d("7.77"), []decimal.Decimal{d("0"), d("0")})
	if !got[0].IsZero() || !got[1].Equal(d("7.77")) {
		t.Fatalf("pesos zerados: %v", got)
	}
}
