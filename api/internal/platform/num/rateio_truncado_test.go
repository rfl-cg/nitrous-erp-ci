package num

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// TEST-105: RatearIgual e RatearTruncado dividem o valor de um recebível de cartão em parcelas. Sem banco.

func rd(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func partesTexto(ds []decimal.Decimal) string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.StringFixed(2)
	}
	return strings.Join(out, "|")
}

func somaDe(ds []decimal.Decimal) decimal.Decimal {
	s := decimal.Zero
	for _, d := range ds {
		s = s.Add(d)
	}
	return s
}

func TestRatearTabela(t *testing.T) {
	casos := []struct {
		total string
		n     int
		want  string
	}{
		{"100.00", 1, "100.00"},
		{"0.00", 1, "0.00"},
		{"100.00", 3, "33.33|33.33|33.34"},
		{"100.00", 2, "50.00|50.00"},
		{"10.00", 4, "2.50|2.50|2.50|2.50"},
		{"0.01", 2, "0.01|0.00"},
		{"0.02", 3, "0.01|0.01|0.00"},
		// A última leva a diferença, inclusive quando as outras arredondam para cima: a última pode ser MENOR que as demais.
		{"100.00", 6, "16.67|16.67|16.67|16.67|16.67|16.65"},
		{"-10.00", 3, "-3.33|-3.33|-3.34"},
	}
	for _, c := range casos {
		t.Run(c.total+" em "+string(rune('0'+c.n)), func(t *testing.T) {
			if got := partesTexto(RatearIgual(rd(c.total), c.n)); got != c.want {
				t.Fatalf("%s; esperava %s", got, c.want)
			}
		})
	}
}

// RatearIgual arredonda cada parte para o centavo mais próximo (meio para cima); RatearTruncado trunca. Por isso, a mesma divisão em
// duas parcelas deixa o centavo que sobra em lados diferentes: no recebível de cartão (pagseguro) e no parcelamento do
// financeiro (repartir com iguais(2)). Os dois testes abaixo FIXAM o comportamento de hoje; decidir se vale unificar está em
// PENDENCIAS.md (TEST-105). Se alguém unificar, estes dois casos mudam de propósito.
func TestRatearECentavoQueSobra(t *testing.T) {
	if got := partesTexto(RatearIgual(rd("0.05"), 2)); got != "0.03|0.02" {
		t.Fatalf("RatearIgual 0,05 em 2: %s; hoje o centavo fica na PRIMEIRA (0.03|0.02)", got)
	}
	if got := partesTexto(RatearTruncado(rd("0.05"), []decimal.Decimal{rd("1"), rd("1")})); got != "0.02|0.03" {
		t.Fatalf("RatearTruncado 0,05 em 2: %s; hoje o centavo fica na ÚLTIMA (0.02|0.03)", got)
	}
}

func TestRatearPesosTabela(t *testing.T) {
	casos := []struct {
		nome, total string
		pesos       []string
		want        string
	}{
		{"pesos iguais", "100.00", []string{"1", "1", "1"}, "33.33|33.33|33.34"},
		{"proporcional", "100.00", []string{"70", "30"}, "70.00|30.00"},
		{"proporcional trunca e a última leva o resto", "10.00", []string{"1", "2", "3"}, "1.66|3.33|5.01"},
		{"um peso só", "100.00", []string{"5"}, "100.00"},
		{"peso zero no meio recebe zero", "100.00", []string{"1", "0", "1"}, "50.00|0.00|50.00"},
		{"peso zero na última: leva a diferença", "100.00", []string{"1", "1", "0"}, "50.00|50.00|0.00"},
		{"pesos com casas", "100.00", []string{"0.5", "1.5"}, "25.00|75.00"},
		{"sem soma positiva: partes iguais, como RatearIgual", "100.00", []string{"0", "0", "0"}, "33.33|33.33|33.34"},
		{"soma negativa: partes iguais", "100.00", []string{"-1", "-1"}, "50.00|50.00"},
		{"sem soma positiva e 0,05 em 2: o arredondamento do RatearIgual", "0.05", []string{"0", "0"}, "0.03|0.02"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			pesos := make([]decimal.Decimal, len(c.pesos))
			for i, p := range c.pesos {
				pesos[i] = rd(p)
			}
			if got := partesTexto(RatearTruncado(rd(c.total), pesos)); got != c.want {
				t.Fatalf("%s; esperava %s", got, c.want)
			}
		})
	}
	if got := RatearTruncado(rd("10.00"), nil); got != nil {
		t.Fatalf("sem pesos: %v; esperava nil", got)
	}
}

// Para qualquer total e quantidade, a soma das partes é o total e (com total não negativo) nenhuma parte é negativa.
func TestRatearPropriedades(t *testing.T) {
	r := rand.New(rand.NewSource(20261215))
	for i := 0; i < 5000; i++ {
		total := RandTotal(r, false)
		n := 1 + r.Intn(24)
		partes := RatearIgual(total, n)
		if len(partes) != n || !somaDe(partes).Equal(total) {
			t.Fatalf("RatearIgual caso %d: %d partes somam %s; total %s (n=%d)", i, len(partes), somaDe(partes), total, n)
		}
		pesos := RandPesos(r, 10)
		partes = RatearTruncado(total, pesos)
		if len(partes) != len(pesos) || !somaDe(partes).Equal(total) {
			t.Fatalf("RatearTruncado caso %d: %d partes somam %s; total %s", i, len(partes), somaDe(partes), total)
		}
		for j, p := range partes {
			if p.IsNegative() {
				t.Fatalf("RatearTruncado caso %d: parte %d negativa (%s)", i, j, p)
			}
			if p.GreaterThan(total) {
				t.Fatalf("RatearTruncado caso %d: parte %d (%s) passa do total %s", i, j, p, total)
			}
		}
	}
}

// RatearIgual sem partes (n <= 0) devolve lista vazia, como RatearTruncado sem pesos (ROB-120): antes, n = 0 entrava em pânico
// (out[n-1]) e n negativo também (make).
func TestRatearIgualSemPartesDevolveVazio(t *testing.T) {
	for _, n := range []int{0, -1, -5} {
		if r := RatearIgual(rd("10.00"), n); len(r) != 0 {
			t.Errorf("RatearIgual(10.00, %d) = %v, queria vazio", n, r)
		}
	}
}

func TestRatearIgual(t *testing.T) {
	r := RatearIgual(decimal.RequireFromString("100"), 3)
	if !r[0].Equal(decimal.RequireFromString("33.33")) || !r[1].Equal(decimal.RequireFromString("33.33")) || !r[2].Equal(decimal.RequireFromString("33.34")) {
		t.Fatalf("rateio: %v", r)
	}
}

func TestRatearTruncado(t *testing.T) {
	d := decimal.RequireFromString
	r := RatearTruncado(d("1.20"), []decimal.Decimal{d("100"), d("50"), d("50")})
	if !r[0].Equal(d("0.60")) || !r[1].Equal(d("0.30")) || !r[2].Equal(d("0.30")) {
		t.Fatalf("rateio por pesos: %v", r)
	}
	r = RatearTruncado(d("1"), []decimal.Decimal{d("1"), d("1"), d("1")})
	if !r[0].Equal(d("0.33")) || !r[1].Equal(d("0.33")) || !r[2].Equal(d("0.34")) {
		t.Fatalf("sobra na última: %v", r)
	}
	if r = RatearTruncado(d("1"), []decimal.Decimal{{}, {}}); !r[0].Equal(d("0.50")) || !r[1].Equal(d("0.50")) {
		t.Fatalf("pesos zerados viram iguais: %v", r)
	}
}
