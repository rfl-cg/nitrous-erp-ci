package relatorios

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/numtest"
)

// DUP-121c (regra 11): o leitor antigo do filtro «acima de X% do limite» (troca de vírgula à mão), mantido só aqui.
// Diferenças esperadas: «1.234,56» (recusado antes) passa a 1234.56; «1e3» (notação científica) passa a ser recusado.
func percentualAcimaAntigo(v string) (*decimal.Decimal, bool) {
	if v := strings.ReplaceAll(strings.TrimSpace(v), ",", "."); v != "" {
		d, err := decimal.NewFromString(v)
		if err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100000)) {
			return nil, false
		}
		return &d, true
	}
	return nil, true
}

func TestPercentualAcima_AntigoXNovo(t *testing.T) {
	for _, in := range append([]string{"100000", "100000,01", "99999,99", "1e1"}, numtest.Entradas...) {
		va, oka := percentualAcimaAntigo(in)
		vn, okn := percentualAcima(in)
		switch {
		case in == "1.234,56":
			if oka || !okn || vn.String() != "1234.56" {
				t.Errorf("%q: antigo ok=%v, novo ok=%v %v", in, oka, okn, vn)
			}
		case strings.ContainsAny(in, "eE") || in == numtest.Longa: // notação científica e mais de 30 caracteres
			if !oka || okn {
				t.Errorf("%q: antigo ok=%v, novo ok=%v", in, oka, okn)
			}
		default:
			if oka != okn || (va == nil) != (vn == nil) || va != nil && va.String() != vn.String() {
				t.Errorf("%q: antigo ok=%v %v, novo ok=%v %v", in, oka, va, okn, vn)
			}
		}
	}
}
