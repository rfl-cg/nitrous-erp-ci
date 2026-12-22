package ibscbs

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// Cópias de FormatarMoeda, FormatarPercentual e da conta de milhar local como eram antes do DUP-134 (br.Milhar, DUP-109).
// A memória de cálculo é documento fiscal: a saída tem que ser a mesma byte a byte.
func agruparAntigo(inteiro string) string {
	neg := strings.HasPrefix(inteiro, "-")
	inteiro = strings.TrimPrefix(inteiro, "-")
	var sb strings.Builder
	for i, ch := range inteiro {
		if i > 0 && (len(inteiro)-i)%3 == 0 {
			sb.WriteByte('.')
		}
		sb.WriteRune(ch)
	}
	if neg {
		return "-" + sb.String()
	}
	return sb.String()
}

func formatarMoedaAntigo(d decimal.Decimal) string {
	p := strings.SplitN(d.RoundBank(2).StringFixed(2), ".", 2)
	return agruparAntigo(p[0]) + "," + p[1]
}

func formatarPercentualAntigo(d decimal.Decimal) string {
	p := strings.SplitN(d.RoundBank(4).StringFixed(4), ".", 2)
	frac := strings.TrimRight(p[1], "0")
	for len(frac) < 2 {
		frac += "0"
	}
	return agruparAntigo(p[0]) + "," + frac
}

func TestFormatarIgualAAntesDoMilharUnico(t *testing.T) {
	valores := []string{"0", "-0", "0.004", "-0.004", "0.005", "0.015", "0.025", "-0.01", "7", "-7", "999.994", "999.995", "1000", "-1000",
		"1234567.89", "-1234567.89", "12345.678", "999999.99", "1000000", "123456789012345678901234567890.12345", "-123456789012345678901234567890.12345",
		"0.00005", "0.12345", "12.3456", "100", "-100.5"}
	for n := 1; n < 2000000; n += 6007 {
		valores = append(valores, decimal.NewFromInt(int64(n)).String(), decimal.NewFromInt(int64(-n)).Div(decimal.NewFromInt(7)).String())
	}
	for _, s := range valores {
		d, err := decimal.NewFromString(s)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		if got, want := FormatarMoeda(d), formatarMoedaAntigo(d); got != want {
			t.Errorf("FormatarMoeda(%s) = %q, antes %q", s, got, want)
		}
		if got, want := FormatarPercentual(d), formatarPercentualAntigo(d); got != want {
			t.Errorf("FormatarPercentual(%s) = %q, antes %q", s, got, want)
		}
	}
}
