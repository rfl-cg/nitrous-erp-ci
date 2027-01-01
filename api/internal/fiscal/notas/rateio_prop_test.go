package notas

import (
	"math/rand"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

func centavos(n int64) decimal.Decimal { return decimal.New(n, -2) }

// RAT-01: «o resto vai para as maiores frações» (notas_origem.ratear). Outra regra de rateio, a do acumulado, vive em
// relatorios.ratear; as duas NÃO dão o mesmo resultado (veja PENDENCIAS.md), por isso não foram unificadas.
func TestRatearMaioresFracoes_Propriedades(t *testing.T) {
	r := rand.New(rand.NewSource(20261203))
	for i := 0; i < 5000; i++ {
		pesos := num.RandPesos(r, 12)
		total := num.RandTotal(r, true)
		out := ratear(total, pesos)
		if len(out) != len(pesos) {
			t.Fatalf("caso %d: tamanho %d, esperado %d", i, len(out), len(pesos))
		}
		soma, somaPesos := decimal.Zero, decimal.Zero
		for j, v := range out {
			if v.IsNegative() {
				t.Fatalf("caso %d: parte negativa %s", i, v)
			}
			if !v.Round(2).Equal(v) {
				t.Fatalf("caso %d: parte %s com mais de 2 casas", i, v)
			}
			if !pesos[j].IsPositive() && !v.IsZero() {
				t.Fatalf("caso %d: peso zero recebeu %s", i, v)
			}
			soma = soma.Add(v)
			somaPesos = somaPesos.Add(pesos[j])
		}
		if total.IsPositive() && somaPesos.IsPositive() {
			for j, v := range out {
				exato := total.Mul(pesos[j]).Div(somaPesos)
				if v.Sub(exato).Abs().GreaterThanOrEqual(centavos(1)) {
					t.Fatalf("caso %d: parte %s longe de %s (mais de 1 centavo)", i, v, exato)
				}
			}
		}
		switch {
		case !somaPesos.IsPositive() || !total.IsPositive():
			if !soma.IsZero() {
				t.Fatalf("caso %d: sem pesos ou sem total deveria devolver zeros, soma %s", i, soma)
			}
		case !soma.Equal(total):
			t.Fatalf("caso %d: soma %s != total %s", i, soma, total)
		}
	}
}

func TestRatearMaioresFracoes_Bordas(t *testing.T) {
	d := decimal.RequireFromString
	// Peso único leva tudo; total negativo ou zero e pesos zerados devolvem zeros (sem dividir por zero).
	if got := ratear(d("10.01"), []decimal.Decimal{d("3")}); !got[0].Equal(d("10.01")) {
		t.Fatalf("peso único: %v", got)
	}
	for _, c := range []struct {
		total  string
		pesos  []string
		nome   string
		espera []string
	}{
		{"-10", []string{"1", "1"}, "total negativo", []string{"0", "0"}},
		{"10", []string{"0", "0"}, "pesos zerados", []string{"0", "0"}},
		// Ponto onde as duas regras divergem: o centavo extra vai para o PRIMEIRO empate de fração.
		{"10", []string{"1", "1", "1"}, "empate", []string{"3.34", "3.33", "3.33"}},
	} {
		var p []decimal.Decimal
		for _, s := range c.pesos {
			p = append(p, d(s))
		}
		got := ratear(d(c.total), p)
		for i, e := range c.espera {
			if !got[i].Equal(d(e)) {
				t.Fatalf("%s: %v, esperado %v", c.nome, got, c.espera)
			}
		}
	}
	if got := ratear(d("5"), nil); len(got) != 0 {
		t.Fatalf("sem pesos: %v", got)
	}
}

// rateioDevolucao: o acumulado das devoluções parciais fecha no original e nunca passa dele.
func TestRateioDevolucao_AcumuladoFechaNoOriginal(t *testing.T) {
	r := rand.New(rand.NewSource(20261203))
	for caso := 0; caso < 2000; caso++ {
		qtdOrig := int64(1 + r.Intn(20))
		total := centavos(int64(1 + r.Intn(1000000)))
		var itens []NotaItem
		var anteriorQtd decimal.Decimal
		soma := decimal.Zero
		restante := qtdOrig
		for restante > 0 {
			q := int64(1 + r.Intn(int(restante)))
			rt := rateioDevolucao{qtd: decimal.NewFromInt(q), qtdOriginal: decimal.NewFromInt(qtdOrig)}
			if len(itens) > 0 {
				rt.antes = &devolvidoAntes{qtd: anteriorQtd, itens: itens}
			}
			v := num.DecOuZero(rt.valor(total.StringFixed(2), func(it NotaItem) string { return it.Subtotal }))
			if v.IsNegative() {
				t.Fatalf("caso %d: devolução negativa %s", caso, v)
			}
			soma = soma.Add(v)
			if soma.GreaterThan(total) {
				t.Fatalf("caso %d: soma %s passou do original %s", caso, soma, total)
			}
			itens = append(itens, NotaItem{Subtotal: num.S2(v)})
			anteriorQtd = anteriorQtd.Add(decimal.NewFromInt(q))
			restante -= q
		}
		if !soma.Equal(total) {
			t.Fatalf("caso %d: devolvido tudo, soma %s != original %s", caso, soma, total)
		}
	}
}
