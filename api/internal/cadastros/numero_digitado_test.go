package cadastros

import (
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/numtest"
)

// DUP-121c (regra 11): os leitores antigos do limite de crédito e do percentual do funcionário (troca de vírgula à mão),
// mantidos só aqui. Diferença esperada: «1.234,56» deixa de ser recusado quando cabe no campo (no limite de crédito, 1234.56).
func limiteCreditoAntigo(f apperr.Fields, v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.ReplaceAll(strings.TrimSpace(*v), ",", ".")
	switch {
	case s == "":
		return nil
	case !reValor.MatchString(s):
		f.Add("limite_credito", "Valor inválido. Ex.: 1500.00")
		return v
	}
	return &s
}

func pctAntigo(f apperr.Fields, campo string, v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.ReplaceAll(strings.TrimSpace(*v), ",", ".")
	if s == "" {
		return nil
	}
	if !rePct.MatchString(s) {
		f.Add(campo, "Percentual inválido.")
		return nil
	}
	var n float64
	fmt.Sscan(s, &n)
	if n > 100 {
		f.Add(campo, "Use um valor entre 0 e 100.")
	}
	return &s
}

func ptrTexto(s string) *string { return &s }

func textoOuNil(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestLimiteCredito_AntigoXNovo(t *testing.T) {
	for _, in := range append([]string{"999999999999,99", "9999999999999", "1500,00", "1.500,00", "1500.005"}, numtest.Entradas...) {
		fa, fn := apperr.Fields{}, apperr.Fields{}
		va, vn := limiteCreditoAntigo(fa, ptrTexto(in)), limiteCredito(fn, ptrTexto(in))
		if in == "1.234,56" || in == "1.500,00" {
			if len(fa) == 0 || len(fn) != 0 || textoOuNil(vn) != strings.ReplaceAll(strings.ReplaceAll(in, ".", ""), ",", ".") {
				t.Errorf("%q: antigo=%v %s, novo=%v %s; esperava recusado antes e aceito agora", in, fa, textoOuNil(va), fn, textoOuNil(vn))
			}
			continue
		}
		if fa["limite_credito"] != fn["limite_credito"] || textoOuNil(va) != textoOuNil(vn) && len(fa) == 0 {
			t.Errorf("%q: antigo=%v %s, novo=%v %s", in, fa, textoOuNil(va), fn, textoOuNil(vn))
		}
	}
	if limiteCredito(apperr.Fields{}, nil) != nil {
		t.Error("nil devia continuar nil")
	}
}

func TestPctFuncionario_AntigoXNovo(t *testing.T) {
	for _, in := range append([]string{"100", "100,00", "100,01", "99,99", "101", "5,555"}, numtest.Entradas...) {
		fa, fn := apperr.Fields{}, apperr.Fields{}
		va, vn := pctAntigo(fa, "p", ptrTexto(in)), pct(fn, "p", ptrTexto(in))
		if in == "1.234,56" { // 4 dígitos antes da vírgula: não cabe em \d{1,3}; continua recusado, agora pelo mesmo motivo de formato
			if fa["p"] != "Percentual inválido." || fn["p"] != "Percentual inválido." {
				t.Errorf("%q: antigo=%v novo=%v", in, fa, fn)
			}
			continue
		}
		if fa["p"] != fn["p"] || textoOuNil(va) != textoOuNil(vn) {
			t.Errorf("%q: antigo=%v %s, novo=%v %s", in, fa, textoOuNil(va), fn, textoOuNil(vn))
		}
	}
}
