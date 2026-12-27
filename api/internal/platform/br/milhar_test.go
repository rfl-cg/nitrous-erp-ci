package br

import (
	"regexp"
	"testing"
)

func TestMilharInt(t *testing.T) {
	casos := map[int]string{
		0:        "0",
		999:      "999",
		1000:     "1.000",
		10000:    "10.000",
		1234567:  "1.234.567",
		-1234567: "-1.234.567",
	}
	for n, want := range casos {
		if got := MilharInt(n); got != want {
			t.Errorf("MilharInt(%d) = %q, esperava %q", n, got, want)
		}
	}
}

func TestMilhar(t *testing.T) {
	casos := map[string]string{
		"":         "",
		"0":        "0",
		"999":      "999",
		"1000":     "1.000",
		"1234567":  "1.234.567",
		"-1234567": "-1.234.567",
		"-999":     "-999",
	}
	for in, want := range casos {
		if got := Milhar(in); got != want {
			t.Errorf("Milhar(%q) = %q, esperava %q", in, got, want)
		}
	}
}

// Guarda de arquitetura (DUP-109): ninguém escreve o laço «ponto a cada 3 dígitos» (…)%3 == 0 fora daqui; use br.Milhar ou
// br.MilharInt. Exceção: quem calcula módulo 3 por outro motivo (com o motivo e a contagem exata).
var milharNaMao = regexp.MustCompile(`\)\s*%\s*3\s*==\s*0`)

var milharNaMaoPermitido = map[string]excecao{
	"platform/qr/qr.go": {1, "módulo 3 da máscara do QR (x+y)%3, não é agrupamento de milhar"},
}

func TestNinguemAgrupaMilharNaMao(t *testing.T) {
	guardaDeFontes(t, milharNaMao, milharNaMaoPermitido, "use br.Milhar ou br.MilharInt")
}

// Caso plantado: a guarda pega o laço de milhar em todas as formas usadas no projeto e não pega o resto.
func TestMilharNaMaoPegaOLaco(t *testing.T) {
	for _, src := range []string{
		"if i > 0 && (len(inteiro)-i)%3 == 0 {",
		"if k > 0 && (len(i)-k) % 3 == 0 {",
	} {
		if !milharNaMao.MatchString(src) {
			t.Errorf("a guarda deixaria passar: %q", src)
		}
	}
	for _, src := range []string{
		"if i%3 == 0 {",
		"n := 3 * k",
		"if (x+y)%3 != 0 {",
	} {
		if milharNaMao.MatchString(src) {
			t.Errorf("a guarda pegou o que não é milhar: %q", src)
		}
	}
}

func TestNumero(t *testing.T) {
	for entra, quer := range map[string]string{"0": "0", "1.234": "1,234", "1000": "1.000", "1234567.5": "1.234.567,5", "-1000.25": "-1.000,25",
		"": "", "abc": "abc", "1e6": "1e6", "1.2.3": "1.2.3", "Sim": "Sim"} {
		if got := Numero(entra); got != quer {
			t.Errorf("Numero(%q) = %q, quero %q", entra, got, quer)
		}
	}
}
