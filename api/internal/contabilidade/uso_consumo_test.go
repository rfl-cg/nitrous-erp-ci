package contabilidade

import "testing"

func TestCFOPUsoConsumo(t *testing.T) {
	for _, c := range []struct {
		cfop string
		st   bool
		quer string
	}{
		{"1102", false, "1556"}, {"2101", false, "2556"}, {"1405", true, "1407"}, {"2102", true, "2407"},
		{"3102", true, "3556"},  // a importação não tem CFOP de ST
		{"1656", true, "1653"},  // combustível comprado por consumidor
		{"2152", false, "2557"}, // transferência
		{"1409", true, "1557"},  // transferência com ST
		{"1551", false, "1556"}, // bem usado que o fornecedor baixou e a loja consome
		{"1253", false, "1253"}, // energia: já diz a destinação
		{"2353", false, "2353"}, // transporte
		{"1910", false, "1910"}, // bonificação
		{"", false, ""},
	} {
		if got := cfopUsoConsumo(c.cfop, c.st); got != c.quer {
			t.Errorf("cfopUsoConsumo(%q, %v) = %q, queria %q", c.cfop, c.st, got, c.quer)
		}
	}
}
