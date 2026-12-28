package num

import "testing"

// ROB-142: a regra do número de planilha, com os casos ambíguos. Sem banco.
func TestDaPlanilha(t *testing.T) {
	casos := []struct{ celula, semMilhar, daPlanilha string }{
		// ponto decimal: não perde o ponto
		{"1500.5", "1500.5", "1500.5"},
		{"1500.00", "1500.00", "1500.00"},
		{"1500.50", "1500.50", "1500.50"},
		{"0.75", "0.75", "0.75"},
		{"1.5", "1.5", "1.5"},
		{"1.50", "1.50", "1.50"},
		{"12.34", "12.34", "12.34"},
		{"1.2345", "1.2345", "1.2345"},
		{"1500.500", "1500.500", "1500.500"}, // quatro dígitos antes do ponto: não é grupo de milhar
		{"0.500", "0.500", "0.500"},          // zero à esquerda: não é milhar
		{"-0.750", "-0.750", "-0.750"},
		// ponto de milhar
		{"1.500", "1500", "1500"},
		{"15.000", "15000", "15000"},
		{"150.000", "150000", "150000"},
		{"1.234.567", "1234567", "1234567"},
		{"-1.500", "-1500", "-1500"},
		{"R$ 2.500", "2500", "2500"},
		// com vírgula: formato brasileiro
		{"1.500,50", "1.500,50", "1500.50"},
		{"R$ 1.234,56", "1.234,56", "1234.56"},
		{"R$ 1.500,00", "1.500,00", "1500.00"},
		{"1500,50", "1500,50", "1500.50"},
		{"0,75", "0,75", "0.75"},
		// o que não é número volta como veio
		{"1.2,3", "1.2,3", "1.2,3"},
		{"1,234.56", "1,234.56", "1,234.56"},
		{"1.234.56", "1.234.56", "1.234.56"},
		{"abc", "abc", "abc"},
		{"", "", ""},
		{"  R$  ", "", ""},
		{"1500", "1500", "1500"},
	}
	for _, c := range casos {
		if got := SemMilhar(c.celula); got != c.semMilhar {
			t.Errorf("SemMilhar(%q) = %q, queria %q", c.celula, got, c.semMilhar)
		}
		if got := DaPlanilha(c.celula); got != c.daPlanilha {
			t.Errorf("DaPlanilha(%q) = %q, queria %q", c.celula, got, c.daPlanilha)
		}
	}
}
