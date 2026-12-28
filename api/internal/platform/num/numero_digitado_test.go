package num

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// Leitores antigos que o DUP-121 trocou por Texto (frete, canais, fiscal, relatórios, itens/alternativos), mantidos só aqui
// para provar que todo número aceito antes continua com o mesmo valor (regra 11).
func virgulaAMaoAntigo(s string) (decimal.Decimal, bool) { // ReplaceAll, com ou sem TrimSpace
	d, err := decimal.NewFromString(strings.ReplaceAll(strings.TrimSpace(s), ",", "."))
	return d, err == nil
}

func virgulaUmaAntigo(s string) (decimal.Decimal, bool) { // itens/alternativos: Replace(…, 1)
	d, err := decimal.NewFromString(strings.Replace(strings.TrimSpace(s), ",", ".", 1))
	return d, err == nil
}

// itensDecAntigo é a cópia do antigo itens.dec, trocado por Dec.
func itensDecAntigo(f apperr.Fields, campo, s string) decimal.Decimal {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	if s == "" {
		return decimal.Zero
	}
	if strings.Count(s, ".") > 1 {
		i := strings.LastIndex(s, ".")
		s = strings.ReplaceAll(s[:i], ".", "") + s[i:]
	}
	if !reNum.MatchString(s) {
		f.Add(campo, "Número inválido.")
		return decimal.Zero
	}
	d, _ := decimal.NewFromString(s)
	return d
}

var entradasDigitadas = []string{"10", "10,5", "10.5", "1.234,56", "1234.56", "1234,56", "12,5", "1.234.567", "1,234.56", "1,234.5", "12,345.6", "1,234",
	"1.234", "", " ", " 7,5 ", "-3,5", "-10", "0", "0,005", ",5", ".5", "1.", "abc", "1,2,3", "1e3", "+2", "1.234,5678", "1.234,56789"}

// Toda entrada aceita pelas trocas à mão continua com o mesmo valor em Texto; a única que saiu é a notação científica («1e3»),
// que ninguém digita num campo de valor. «1.234,56», recusada antes, passa a 1234.56.
func TestTexto_MesmoValorQueAsTrocasAMao(t *testing.T) {
	for _, antigo := range []struct {
		nome string
		ler  func(string) (decimal.Decimal, bool)
	}{{"ReplaceAll", virgulaAMaoAntigo}, {"Replace1", virgulaUmaAntigo}} {
		for _, in := range entradasDigitadas {
			velho, okVelho := antigo.ler(in)
			novo, okNovo := Texto(in)
			switch {
			case okVelho && strings.ContainsAny(in, "eE"):
				if okNovo {
					t.Errorf("%s: Texto(%q) aceitou notação científica", antigo.nome, in)
				}
			case okVelho && (!okNovo || !novo.Equal(velho)):
				t.Errorf("%s(%q)=%s, Texto=%s ok=%v: mudou o valor de uma entrada aceita", antigo.nome, in, velho, novo, okNovo)
			}
		}
	}
	if _, ok := virgulaAMaoAntigo("1.234,56"); ok {
		t.Fatal("a troca à mão deveria recusar 1.234,56 (é o defeito do DUP-121)")
	}
	if d, ok := Texto("1.234,56"); !ok || d.String() != "1234.56" {
		t.Fatalf("Texto(1.234,56) = %s %v", d, ok)
	}
	// Ponto depois da vírgula (milhar em vírgula do inglês) era recusado pelas trocas à mão e continua recusado: lido pela
	// vírgula, daria um valor mil vezes menor.
	for _, in := range []string{"1,234.56", "1,234.5", "12,345.6"} {
		if d, ok := Texto(in); ok {
			t.Errorf("Texto(%q) = %s, deveria recusar", in, d)
		}
	}
}

// itens.dec → Dec: o mesmo valor em tudo o que o antigo aceitava, menos «1.234.567» (lido 1234,567), o milhar em vírgula do
// inglês («1,234.56», «1,234.5», «12,345.6», lidos 1234,56, 1234,5 e 12345,6) e «1,2,3» (lido 12,3), que agora são
// «Número inválido.» (registrado no PENDENCIAS.md).
func TestDec_MesmoValorQueItensDec(t *testing.T) {
	mudaram := map[string]bool{"1.234.567": true, "1,234.56": true, "1,234.5": true, "12,345.6": true, "1,2,3": true}
	for _, in := range entradasDigitadas {
		fv, fn := apperr.Fields{}, apperr.Fields{}
		velho, novo := itensDecAntigo(fv, "x", in), Dec(fn, "x", in)
		if mudaram[in] {
			if len(fv) != 0 || len(fn) == 0 || fn["x"] != "Número inválido." {
				t.Errorf("%q: antigo=%s %v, novo=%s %v; esperava aceito antes e «Número inválido.» agora", in, velho, fv, novo, fn)
			}
			continue
		}
		if len(fv) == 0 && (len(fn) != 0 || !novo.Equal(velho)) {
			t.Errorf("itens.dec(%q)=%s, Dec=%s %v: mudou o valor de uma entrada aceita", in, velho, novo, fn)
		}
	}
	for in, want := range map[string]string{"10": "10", "10,5": "10.5", "10.5": "10.5", "1.234,56": "1234.56", "": "0", "-3,5": "-3.5"} {
		f := apperr.Fields{}
		if d := Dec(f, "x", in); len(f) != 0 || d.String() != want {
			t.Errorf("Dec(%q) = %s %v, quero %s", in, d, f, want)
		}
	}
}

// Milhar mal posto (DUP-121, revisão): Normalizar só tira os pontos da parte inteira quando estão em grupos de três; o resto volta
// com a vírgula e nenhum leitor o aceita, em vez de virar um valor errado («1.2,3» → 12,3).
func TestNormalizar_MilharMalPostoRecusado(t *testing.T) {
	for _, in := range []string{"1.2,3", "12.5,5", "000.,5", "1.23,456", "1.234.5,6", "12.345.67,8", "1.234.56", "1,234.56", ".,5", "1..234,5"} {
		if got := Normalizar(in); strings.Contains(in, ",") && !strings.Contains(got, ",") {
			t.Errorf("Normalizar(%q) = %q, devia manter a vírgula", in, got)
		}
		if d, ok := Texto(in); ok {
			t.Errorf("Texto(%q) = %s, devia recusar", in, d)
		}
		f := apperr.Fields{}
		if Dec(f, "x", in); f["x"] != "Número inválido." {
			t.Errorf("Dec(%q): %v", in, f)
		}
	}
	for in, want := range map[string]string{"1.234,56": "1234.56", "12.345.678,9": "12345678.9", "-1.234,5": "-1234.5", "+999.999,99": "+999999.99", "123,4": "123.4", "1234,5": "1234.5", " 1.000,00 ": "1000.00", "1.234": "1.234", "1234.56": "1234.56", "0,5": "0.5"} {
		if got := Normalizar(in); got != want {
			t.Errorf("Normalizar(%q) = %q, quero %q", in, got, want)
		}
	}
}
