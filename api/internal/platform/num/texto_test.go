package num

import (
	"encoding/json"
	"math/rand"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

func dec(t *testing.T, s string) decimal.Decimal {
	t.Helper()
	d, ok := Texto(s)
	if !ok {
		t.Fatalf("Texto(%q) recusou", s)
	}
	return d
}

func TestTextoSomaExata(t *testing.T) {
	// 0,10 + 0,20 = 0,30 (em float64 dá 0.30000000000000004)
	if got := dec(t, "0,10").Add(dec(t, "0,20")); !got.Equal(dec(t, "0,30")) {
		t.Fatalf("0,10+0,20 = %s", got)
	}
	if got := dec(t, "19,90").Mul(decimal.NewFromInt(3)); got.String() != "59.7" {
		t.Fatalf("19,90*3 = %s", got)
	}
	// 1,15 * 100 em float64 vale 114.99999999999999
	if got := dec(t, "1,15").Shift(2).IntPart(); got != 115 {
		t.Fatalf("1,15 em centavos = %d", got)
	}
}

func TestTextoFormatos(t *testing.T) {
	casos := map[string]string{
		"1.234,56": "1234.56", "1234,56": "1234.56", "1234.56": "1234.56",
		"19,9": "19.9", "1,999": "1.999", "0,005": "0.005", "-2,5": "-2.5", ".5": "0.5", "10.000,001": "10000.001",
	}
	for in, want := range casos {
		if got := dec(t, in); got.String() != want {
			t.Errorf("Texto(%q) = %s, quero %s", in, got, want)
		}
	}
	// 0,005 em centavos arredonda como o módulo de concorrentes: Shift(2).Round(0), meio para cima
	if got := dec(t, "0,005").Shift(2).Round(0).IntPart(); got != 1 {
		t.Errorf("0,005 em centavos = %d", got)
	}
	// DUP-121 (regra 11, mudança justificada): «1,234.56» (milhar em vírgula, estilo US) era lido como 1,23456, mil vezes
	// menor do que quem digitou quis; ponto depois da vírgula não é formato brasileiro e passa a ser recusado.
	for _, ruim := range []string{"1,234.56", "1,234.5", "12,345.6", "1,2.3", "", "  ", "abc", "1e3", "NaN", "Inf", "0x10", "1..2", "--1", "1e999999999", "12345678901234567890123456789012345"} {
		if _, ok := Texto(ruim); ok {
			t.Errorf("Texto(%q) deveria recusar", ruim)
		}
	}
}

// Propriedade: o que Dec aceita, Texto lê igual; centavos sorteados voltam exatos; somar em qualquer ordem dá o mesmo total.
func TestTextoPropriedade(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 5000; i++ {
		cent := r.Int63n(1_000_000_000_00) - 500_000_000_00
		d := decimal.New(cent, -2)
		for _, s := range []string{d.StringFixed(2), br.Moeda(d.StringFixed(2))} {
			campos := apperr.Fields{}
			via := Dec(campos, "v", s)
			got, ok := Texto(s)
			if !ok || len(campos) != 0 || !got.Equal(via) || !got.Equal(d) || got.Shift(2).IntPart() != cent {
				t.Fatalf("%q: Texto=%s Dec=%s esperado=%s", s, got, via, d)
			}
		}
	}
	for i := 0; i < 500; i++ {
		var a, b decimal.Decimal
		var xs []decimal.Decimal
		for j := 0; j < 20; j++ {
			xs = append(xs, decimal.New(r.Int63n(100_00), -2))
		}
		for _, x := range xs {
			a = a.Add(x)
		}
		r.Shuffle(len(xs), func(i, j int) { xs[i], xs[j] = xs[j], xs[i] })
		for _, x := range xs {
			b = b.Add(x)
		}
		if !a.Equal(b) {
			t.Fatal("soma depende da ordem")
		}
	}
}

func TestDeJSON(t *testing.T) {
	var v map[string]any
	_ = json.Unmarshal([]byte(`{"a":0.00001,"b":1500000,"c":"19,90","d":true}`), &v)
	for k, want := range map[string]string{"a": "0.00001", "b": "1500000", "c": "19.9"} {
		d, ok := DeJSON(v[k])
		if !ok || d.String() != want {
			t.Errorf("%s = %s (%v)", k, d, ok)
		}
	}
	if _, ok := DeJSON(v["d"]); ok {
		t.Error("booleano não é número")
	}
	if got := JSONNumber(dec(t, "19,90")); got.String() != "19.9" {
		t.Errorf("JSONNumber = %s", got)
	}
}

func FuzzTexto(f *testing.F) {
	for _, s := range []string{"", "1.234,56", "1e100", "-0,0001", "999999999999,9999", "1,234.56"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 512 {
			return
		}
		d, ok := Texto(s)
		if ok {
			if re, ok2 := Texto(d.String()); !ok2 || !re.Equal(d) {
				t.Fatalf("decimal canônico mudou ao ser relido: %q", s)
			}
		}
	})
}
