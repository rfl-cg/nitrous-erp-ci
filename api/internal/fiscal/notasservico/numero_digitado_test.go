package notasservico

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/numtest"
)

// DUP-121c (regra 11): o leitor antigo de decCampo (troca de vírgula à mão), mantido só aqui. Diferenças esperadas: «1.234,56»
// (recusado antes) passa a 1234.56; «1e3» (notação científica) passa a «Número inválido.»; «1,234.56» segue recusado.
func decCampoAntigo(f apperr.Fields, campo, s string) decimal.Decimal {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	if s == "" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		f.Add(campo, "Número inválido.")
		return decimal.Zero
	}
	if d.IsNegative() {
		f.Add(campo, "Não pode ser negativo.")
	}
	return d
}

func TestDecCampo_AntigoXNovo(t *testing.T) {
	for _, in := range append([]string{"999999999999", "999999999999,99", "1000000000000", "99", "99,99", "1e1"}, numtest.Entradas...) {
		fa, fn := apperr.Fields{}, apperr.Fields{}
		va, vn := decCampoAntigo(fa, "x", in), num.DecCampo(fn, "x", in, false)
		switch {
		case in == "1.234,56":
			if fa["x"] != "Número inválido." || len(fn) != 0 || vn.String() != "1234.56" {
				t.Errorf("%q: antigo=%v novo=%s %v", in, fa, vn, fn)
			}
		case strings.ContainsAny(in, "eE") || in == numtest.Longa: // notação científica e mais de 30 caracteres
			if len(fa) != 0 || fn["x"] != "Número inválido." {
				t.Errorf("%q: antigo=%v novo=%v", in, fa, fn)
			}
		default:
			if fa["x"] != fn["x"] || va.String() != vn.String() {
				t.Errorf("%q: antigo=%s %v, novo=%s %v", in, va, fa, vn, fn)
			}
		}
	}
	// Os limites de dinheiro() e percentual() seguem iguais sobre o valor lido.
	f := apperr.Fields{}
	if v := dinheiro(f, "x", "1.234,56"); len(f) != 0 || v.String() != "1234.56" {
		t.Errorf("dinheiro: %s %v", v, f)
	}
	if percentual(f, "p", "100"); f["p"] != "Informe um percentual entre 0 e 99." {
		t.Errorf("percentual: %v", f)
	}
}
