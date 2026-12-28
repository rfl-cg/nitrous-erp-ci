package relatorios

import (
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/numtest"
)

// lerNumeroAntigo é o lerNumero() de antes do DUP-248 (troca de vírgula e ponto à mão), mantido só aqui (regra 11).
func lerNumeroAntigo(s string) (decimal.Decimal, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if s == "" {
		return decimal.Zero, false
	}
	if strings.Contains(s, ",") {
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	}
	d, err := decimal.NewFromString(s)
	return d, err == nil
}

// Diferenças esperadas (PENDENCIAS, DUP-248): milhar mal posto («1.2,3» valia 12,3) deixa de ser número; notação científica e
// texto de mais de 30 caracteres, que a célula do catálogo nunca traz, também (mesmas regras de num.Texto).
func TestLerNumero_AntigoXNovo(t *testing.T) {
	entradas := append([]string{"12,5%", "1.234,56%", " 9,9 % ", "R$ 5", "1.2,3", "12.5,5", "1.2,3%", "+5", ".5", "5.", "1E-2", "inf", "NaN", "1,234.56"}, numtest.Entradas...)
	for _, in := range entradas {
		da, oka := lerNumeroAntigo(in)
		dn, okn := lerNumero(in)
		mudou := oka != okn || oka && !da.Equal(dn)
		esperado := slices.Contains(numtest.MilharMalPosto, strings.TrimSuffix(strings.TrimSpace(in), "%")) || strings.ContainsAny(in, "eE") || in == numtest.Longa
		switch {
		case mudou && !esperado:
			t.Errorf("%q: antigo %v %v, novo %v %v", in, da, oka, dn, okn)
		case mudou && okn:
			t.Errorf("%q: o que mudou devia deixar de ser número, virou %v", in, dn)
		}
	}
}

// «1.2,3» não é número (antes valia 12,3).
func TestLerNumero_MilharMalPostoNaoEhNumero(t *testing.T) {
	for _, in := range []string{"1.2,3", "12.5,5", "1.23,456", "1.234.5,6"} {
		if d, ok := lerNumero(in); ok {
			t.Errorf("lerNumero(%q) = %v, queria recusar", in, d)
		}
	}
	for in, quer := range map[string]string{"1234.56": "1234.56", "1.234,56": "1234.56", "12,5%": "12.5", "1.234": "1.234"} {
		if d, ok := lerNumero(in); !ok || d.String() != quer {
			t.Errorf("lerNumero(%q) = %v %v, queria %s", in, d, ok, quer)
		}
	}
}
