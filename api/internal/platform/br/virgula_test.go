package br

import (
	"regexp"
	"testing"

	"github.com/shopspring/decimal"
)

func TestVirgula(t *testing.T) {
	casos := map[string]string{
		"":          "",
		"0":         "0",
		"0.5":       "0,5",
		"0.00":      "0,00",
		"1234.567":  "1234,567", // sem milhar
		"1234":      "1234",
		"-1234.5":   "-1234,5",
		"-0.50":     "-0,50",
		"1,5":       "1,5",
		"1.234.567": "1,234.567", // só o primeiro ponto (um decimal nunca tem dois)
	}
	for de, para := range casos {
		if got := Virgula(de); got != para {
			t.Errorf("Virgula(%q) = %q, queria %q", de, got, para)
		}
	}
}

func TestVirgulaDe(t *testing.T) {
	casos := []struct {
		d     string
		casas int32
		want  string
	}{
		{"0", 2, "0,00"},
		{"0.5", 2, "0,50"},
		{"1234.567", 2, "1234,57"},
		{"1234.567", 3, "1234,567"},
		{"1234567.5", 0, "1234568"},
		{"-1234.5", 2, "-1234,50"},
		{"-0.004", 2, "0,00"},
		{"2.5", 5, "2,50000"},
	}
	for _, c := range casos {
		d, _ := decimal.NewFromString(c.d)
		if got := VirgulaDe(d, c.casas); got != c.want {
			t.Errorf("VirgulaDe(%s, %d) = %q, queria %q", c.d, c.casas, got, c.want)
		}
		// a mesma saída da conta antiga escrita à mão
		if antigo := regexp.MustCompile(`\.`).ReplaceAllString(d.StringFixed(c.casas), ","); antigo != VirgulaDe(d, c.casas) {
			t.Errorf("saída diferente da antiga: %q vs %q", antigo, VirgulaDe(d, c.casas))
		}
	}
}

// Formas vigiadas (DUP-50b): strings/bytes .Replace/.ReplaceAll com «.» → «,» (aspas ou acento grave, argumentos em linhas
// seguidas) e NewReplacer com o par «.», «,» em qualquer posição (os argumentos vêm em pares «de, para»).
const (
	litPonto    = "(?:\"\\.\"|`\\.`)"
	litVirgula  = "(?:\",\"|`,`)"
	litQualquer = "(?:\"[^\"\\n]*\"|`[^`]*`)"
)

var virgulaNaMao = regexp.MustCompile(
	`Replace(?:All)?\(\s*(?:[^\n]*[,(]\s*\n\s*)*[^\n]*?` + litPonto + `\s*,\s*` + litVirgula + `|` +
		`NewReplacer\(\s*(?:` + litQualquer + `\s*,\s*` + litQualquer + `\s*,\s*)*` + litPonto + `\s*,\s*` + litVirgula)

// Exceções justificadas, com a contagem exata de usos por arquivo (a vírgula que não é de decimal).
var virgulaNaMaoPermitido = map[string]excecao{}

// Guarda de arquitetura (DUP-50): ninguém troca ponto por vírgula na mão (Replace/ReplaceAll(…, ".", ",")) fora daqui; use br.Virgula
// ou br.VirgulaDe (sem milhar) ou br.Moeda/br.Reais (com milhar).
func TestNinguemTrocaPontoPorVirgulaNaMao(t *testing.T) {
	guardaDeFontes(t, virgulaNaMao, virgulaNaMaoPermitido, "troque por br.Virgula ou br.VirgulaDe (sem milhar) ou br.Moeda/br.Reais (com milhar)")
}

// Caso plantado: a guarda enxerga todas as formas e não se confunde com a leitura («1.234,56» → «1234.56») nem com a
// limpeza de pontuação (IE, CNPJ, comparação de números).
func TestGuardaDaVirgulaEnxergaOCasoPlantado(t *testing.T) {
	for _, s := range []string{
		`return strings.ReplaceAll(v, ".", ",")`,
		`x := strings.Replace(d.StringFixed(2), ".", ",", 1)`,
		`strings.ReplaceAll(s,".",",")`,
		`strings.NewReplacer(".", ",").Replace(s)`,
		`strings.NewReplacer("x", "y", ".", ",").Replace(s)`,
		`strings.NewReplacer("a", "b", "c", "d", ".", ",")`,
		"strings.NewReplacer(`.`, `,`).Replace(s)",
		"strings.ReplaceAll(s, `.`, `,`)",
		"strings.Replace(s, `.`, \",\", 1)",
		"strings.ReplaceAll(\n\ts,\n\t\".\",\n\t\",\",\n)",
		"strings.NewReplacer(\n\t\"x\", \"y\",\n\t\".\", \",\",\n)",
		`bytes.Replace(b, ".", ",", -1)`,
		`bytes.ReplaceAll(b, ".", ",")`,
	} {
		if !virgulaNaMao.MatchString(s) {
			t.Errorf("a guarda não pegou: %s", s)
		}
	}
	for _, s := range []string{
		`strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")`,
		`strings.Replace(s, ",", ".", 1)`,
		`strings.NewReplacer(",", ".")`,
		`strings.NewReplacer(".", "", ",", "")`,
		`strings.NewReplacer(".", "", "-", "", "/", "")`,
		`strings.NewReplacer(".", "-", ",", ".")`,
		"strings.NewReplacer(`.`, ``, `,`, ``)",
		`strings.ReplaceAll(ie, ".", "")`,
		"strings.ReplaceAll(\n\tcnpj,\n\t\".\",\n\t\"\",\n)",
		"x := strings.Replace(s, \",\", \".\", 1)\ny := f(\".\", \",\")",
	} {
		if virgulaNaMao.MatchString(s) {
			t.Errorf("a guarda pegou o que não devia: %s", s)
		}
	}
}
