package correios

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/numtest"
)

// moedaAntiga é o UnmarshalJSON de antes do DUP-248 (troca de vírgula e ponto à mão), mantido só aqui (regra 11).
func moedaAntiga(b []byte) (decimal.Decimal, error) {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		return decimal.Zero, nil
	}
	s := strings.Trim(string(b), `"`)
	if strings.Contains(s, ",") {
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	}
	if s == "" {
		return decimal.Zero, nil
	}
	return decimal.NewFromString(s)
}

// Diferenças esperadas (PENDENCIAS, DUP-248): milhar mal posto («1.2,3» valia 12,3) passa a dar erro; espaço dentro das aspas
// («" 28,50 "») e notação científica seguem a regra de num.Texto (o primeiro é aceito, a segunda recusada).
func TestMoeda_AntigoXNovo(t *testing.T) {
	entradas := append([]string{"1.2,3", "12.5,5", "28,50", "1.234,56", "12.3", "+5", ".5", "5.", "1E-2", "inf", "NaN", "1,234.56", " 28,50 ", "  "}, numtest.Entradas...)
	for _, in := range entradas {
		for _, bruto := range []string{`"` + in + `"`, in} {
			if strings.TrimSpace(bruto) == "" {
				continue
			}
			da, ea := moedaAntiga([]byte(bruto))
			var m moeda
			en := m.UnmarshalJSON([]byte(bruto))
			mudou := (ea == nil) != (en == nil) || ea == nil && !da.Equal(m.Decimal)
			if !mudou {
				continue
			}
			sem := strings.TrimSpace(in)
			esperado := slices.Contains(numtest.MilharMalPosto, in) && en != nil || // milhar mal posto passa a erro
				strings.ContainsAny(in, "eE") && en != nil || in == numtest.Longa && en != nil ||
				sem != in && ea != nil && en == nil // espaço nas pontas dentro das aspas passa a ser aceito
			if !esperado {
				t.Errorf("%s: antigo %v %v, novo %v %v", bruto, da, ea, m.Decimal, en)
			}
		}
	}
}

func TestMoeda_MilharMalPostoDaErro(t *testing.T) {
	for _, in := range []string{`"1.2,3"`, `"12.5,5"`, `"1.23,456"`} {
		var m moeda
		if err := m.UnmarshalJSON([]byte(in)); err == nil {
			t.Errorf("%s: queria erro, leu %v", in, m.Decimal)
		}
	}
	for in, quer := range map[string]string{`"28,50"`: "28.5", `"1.234,56"`: "1234.56", `12.3`: "12.3", `null`: "0", `""`: "0"} {
		var m moeda
		if err := m.UnmarshalJSON([]byte(in)); err != nil || m.String() != quer {
			t.Errorf("%s: %v %v, queria %s", in, m.Decimal, err, quer)
		}
	}
}
