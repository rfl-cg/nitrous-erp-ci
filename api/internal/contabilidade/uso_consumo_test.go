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
		{"1557", false, "1557"}, // transferência de material de uso (fornecedor 5557)
		{"2557", false, "2557"}, // interestadual (6557)
		{"1552", false, "1557"}, // transferência de bem do ativo (5552) que a loja consome
		{"2557", true, "2557"},  // com ST continua transferência
		{"1551", false, "1556"}, // bem usado que o fornecedor baixou e a loja consome
		{"1253", false, "1253"}, // energia: já diz a destinação
		{"2353", false, "2353"}, // transporte
		{"1910", false, "1910"}, // bonificação
		{"", false, ""},
	} {
		if got := cfopDaDestinacao(c.cfop, c.st, destinoUso); got != c.quer {
			t.Errorf("uso e consumo (%q, %v) = %q, queria %q", c.cfop, c.st, got, c.quer)
		}
	}
}

func TestCFOPAtivoImobilizado(t *testing.T) {
	for _, c := range []struct {
		cfop string
		st   bool
		quer string
	}{
		{"1102", false, "1551"}, {"2101", false, "2551"}, {"1403", true, "1406"}, {"2102", true, "2406"},
		{"3102", true, "3551"},  // a importação não tem CFOP de ST
		{"2152", false, "2552"}, // transferência
		{"1409", true, "1552"},  // transferência com ST
		{"1552", false, "1552"}, // transferência de bem do ativo (fornecedor 5552)
		{"2552", false, "2552"}, // interestadual (6552)
		{"1557", false, "1552"}, // transferência de material de uso (5557) que a loja imobiliza
		{"2552", true, "2552"},  // com ST continua transferência
		{"1551", false, "1551"}, // bem que o fornecedor baixou do ativo dele
		{"1652", true, "1551"},
		{"1910", false, "1910"}, // bonificação
		{"", false, ""},
	} {
		if got := cfopDaDestinacao(c.cfop, c.st, destinoAtivo); got != c.quer {
			t.Errorf("ativo (%q, %v) = %q, queria %q", c.cfop, c.st, got, c.quer)
		}
	}
	if got := cfopDaDestinacao("1102", false, destinoRevenda); got != "1102" {
		t.Errorf("sem marca: %q", got)
	}
}
