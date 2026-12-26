package mercadopago

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/numtest"
)

// decAntigo é o dec() de antes do DUP-248 (separador decidido à mão), mantido só aqui para provar a regra 11.
func decAntigo(s string) decimal.Decimal {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero
	}
	if i, j := strings.LastIndex(s, ","), strings.LastIndex(s, "."); i > j {
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	} else {
		s = strings.ReplaceAll(s, ",", "")
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}

func TestDec_AntigoXNovo(t *testing.T) {
	entradas := append([]string{"1.234.567,8", "1,234,567.8", "1,234,567", "-1,234.56", "+5", "1.2.3,4.5", ",5", ".5", "5,", "5.", ",", ".", "12 345,67", "1e3", "inf", "NaN",
		strings.Repeat("9", 41), "   "}, numtest.Entradas...)
	for _, in := range entradas {
		if a, n := decAntigo(in), dec(in); !a.Equal(n) {
			t.Errorf("%q: antigo %v, novo %v", in, a, n)
		}
	}
	for in, quer := range map[string]string{"1.234,56": "1234.56", "1234.56": "1234.56", "1,234.56": "1234.56", "": "0", "x": "0"} {
		if got := dec(in); got.String() != quer {
			t.Errorf("dec(%q) = %v, queria %s", in, got, quer)
		}
	}
}
