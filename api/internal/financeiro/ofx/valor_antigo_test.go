package ofx

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/numtest"
	"nitrous/api/internal/platform/texto"
)

// valorAntigo é o valor() de antes do DUP-248 (separador decidido à mão), mantido só aqui para provar a regra 11:
// mesmo valor, mesmo erro e mesma mensagem para toda entrada.
func valorAntigo(s string) (decimal.Decimal, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if s == "" {
		return decimal.Zero, erro("Valor ausente em uma linha do extrato.")
	}
	if len(s) > 40 {
		return decimal.Zero, erro("Valor inválido no extrato: %q.", texto.Reticencias(s, 21))
	}
	ponto, virg := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	switch {
	case virg > ponto:
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	case ponto >= 0 && virg >= 0:
		s = strings.ReplaceAll(s, ",", "")
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, erro("Valor inválido no extrato: %q.", s)
	}
	return d, nil
}

func TestValor_AntigoXNovo(t *testing.T) {
	entradas := append([]string{"1.234.567,8", "1,234,567.8", "1,234,567", "-1,234.56", "+5", "1.2.3,4.5", ",5", ".5", "5,", "5.", ",", ".", "12 345,67", "1 234.56",
		"1e3", "inf", "NaN", "1_000", "abc,def", "x.y,z", strings.Repeat("9", 40), strings.Repeat("9", 41), strings.Repeat("ç", 21), "   "}, numtest.Entradas...)
	for _, in := range entradas {
		da, ea := valorAntigo(in)
		dn, en := valor(in)
		if (ea == nil) != (en == nil) || ea != nil && ea.Error() != en.Error() || ea == nil && !da.Equal(dn) {
			t.Errorf("%q: antigo %v %v, novo %v %v", in, da, ea, dn, en)
		}
	}
}
