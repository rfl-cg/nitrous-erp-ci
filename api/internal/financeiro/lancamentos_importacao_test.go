package financeiro

import (
	"testing"

	"nitrous/api/internal/platform/num"
)

func TestMoedaPlanilhaMilharBR(t *testing.T) {
	casos := map[string]string{
		"1.500":     "1500",
		"1.234.567": "1234567",
		"R$ 2.500":  "2500",
		"2.500,00":  "2.500,00", // com vírgula o ponto é milhar e quem lê (num.Moeda) trata
		"1234.56":   "1234.56",
		"12.5":      "12.5",
		"0.500":     "0.500", // zero à esquerda: decimal, não milhar
		"15.000":    "15000",
		"1.50":      "1.50",
		"1234":      "1234",
		"":          "",
	}
	for in, quer := range casos {
		if got := num.SemMilhar(in); got != quer {
			t.Errorf("SemMilhar(%q) = %q, esperava %q", in, got, quer)
		}
	}
}
