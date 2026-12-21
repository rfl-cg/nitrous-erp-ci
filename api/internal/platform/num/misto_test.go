package num

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/numtest"
)

// DUP-248: o texto que pode vir em português ou em inglês na mesma coluna (OFX, Mercado Pago) se lê pelo último separador.
func TestTextoMisto(t *testing.T) {
	casos := []struct {
		in   string
		quer string // "" = não é número
	}{
		{"1.234,56", "1234.56"},
		{"1,234.56", "1234.56"},
		{"1234.56", "1234.56"},
		{"1234,56", "1234.56"},
		{"-1.234,56", "-1234.56"},
		{"-1,234.56", "-1234.56"},
		{"+5", "5"},
		{"1.234.567,8", "1234567.8"},
		{"1,234,567.8", "1234567.8"},
		{" 7,5 ", "7.5"},
		// um separador só nunca é milhar: «1.234» e «1,234» são decimais (o que o OFX e o Mercado Pago sempre fizeram)
		{"1.234", "1.234"},
		{"1,234", "1.234"},
		{"1,234,567", ""}, // vírgula repetida sem ponto: «1.234.567», inválido
		{"1.234.567", ""},
		{"1e3", "1000"}, // notação científica passa, como antes (quem lê arquivo de terceiros limita o texto antes)
		{"", ""},
		{"   ", ""},
		{"abc", ""},
		{"12abc", ""},
		{"1,2,3", ""},
		{"--5", ""},
		{strings.Repeat("9", 41), strings.Repeat("9", 41)}, // sem limite de tamanho aqui: o OFX corta em 40 antes de chamar
	}
	for _, c := range casos {
		d, ok := TextoMisto(c.in)
		if c.quer == "" {
			if ok || !d.IsZero() {
				t.Errorf("TextoMisto(%q) = %v, %v; queria recusar", c.in, d, ok)
			}
			continue
		}
		if !ok || d.String() != c.quer {
			t.Errorf("TextoMisto(%q) = %v, %v; queria %s", c.in, d, ok, c.quer)
		}
	}
}

// A mesma conta que o OFX (valor) e o Mercado Pago (dec) faziam, escrita à mão em cada um, mantida só aqui (regra 11).
func mistoAntigoOFX(s string) (decimal.Decimal, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if s == "" {
		return decimal.Zero, false
	}
	ponto, virg := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case virg > ponto:
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	case ponto >= 0 && virg >= 0:
		s = strings.ReplaceAll(s, ",", "")
	}
	d, err := decimal.NewFromString(s)
	return d, err == nil
}

func mistoAntigoMP(s string) (decimal.Decimal, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero, false
	}
	if i, j := strings.LastIndex(s, ","), strings.LastIndex(s, "."); i > j {
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	} else {
		s = strings.ReplaceAll(s, ",", "")
	}
	d, err := decimal.NewFromString(s)
	return d, err == nil
}

func TestTextoMisto_AntigoXNovo(t *testing.T) {
	entradas := append([]string{"1.234.567,8", "1,234,567.8", "1,234,567", "1.234.567", "-1,234.56", "+5", "9,9,9.9", "1.2.3,4.5", ",5", ".5", "5,", "5.", ",", ".", ",.", ".,",
		"12 345,67", "1 234.56", "1e3", "1E-2", "inf", "NaN", "0x10", "1_000", "٣"}, numtest.Entradas...)
	entradas = append(entradas, strings.Repeat("9", 41), strings.Repeat("9", 38)+",5")
	for _, in := range entradas {
		// o OFX tira todos os espaços (também os do meio): quem chama tira antes; aqui o corpo é o mesmo sem eles
		sem := strings.ReplaceAll(strings.TrimSpace(in), " ", "")
		da, oka := mistoAntigoOFX(in)
		dn, okn := TextoMisto(sem)
		if oka != okn || oka && !da.Equal(dn) {
			t.Errorf("OFX %q: antigo %v %v, novo %v %v", in, da, oka, dn, okn)
		}
		ma, okma := mistoAntigoMP(in)
		mn, okmn := TextoMisto(in)
		if okma != okmn || okma && !ma.Equal(mn) {
			t.Errorf("MP %q: antigo %v %v, novo %v %v", in, ma, okma, mn, okmn)
		}
	}
}

// A mensagem do OFX mostra o texto já normalizado (como antes); o NormalizarMisto não muda um texto sem vírgula nem ponto.
func TestNormalizarMisto(t *testing.T) {
	for in, quer := range map[string]string{"1.234,56": "1234.56", "1,234.56": "1234.56", "1234.56": "1234.56", "abc": "abc", "": "", " 5 ": "5", "1,2,3": "1.2.3"} {
		if got := NormalizarMisto(in); got != quer {
			t.Errorf("NormalizarMisto(%q) = %q, queria %q", in, got, quer)
		}
	}
}
