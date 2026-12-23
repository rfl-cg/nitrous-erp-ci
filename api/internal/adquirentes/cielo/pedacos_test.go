package cielo

import "testing"

// TEST-109: as duas tabelas pequenas da Cielo, conhecidas e desconhecidas.

func TestDescricaoTipoCielo(t *testing.T) {
	for _, c := range []struct{ in, quer string }{
		{"09", "saldo em aberto"},
		{"15", "negociação de recebíveis"},
		{"", "tipo desconhecido"},
		{"99", "tipo desconhecido"},
		{"9", "tipo desconhecido"}, // sem o zero à esquerda não é o «09»
		{" 09", "tipo desconhecido"},
	} {
		if got := descricaoTipo(c.in); got != c.quer {
			t.Errorf("descricaoTipo(%q) = %q, queria %q", c.in, got, c.quer)
		}
	}
}

func TestNomeBandeiraCielo(t *testing.T) {
	for _, c := range []struct{ in, quer string }{
		{"001", "Visa"},
		{"002", "Mastercard"},
		{"007", "Elo"},
		{"040", "Hipercard"},
		{"888", "Pix"},
		{"999", "Bandeira 999"}, // código que a tabela não conhece vira «Bandeira <código>»
		{"123", "Bandeira 123"},
		{"", ""},    // sem código: sem bandeira
		{"0", ""},   // só zeros: sem bandeira
		{"000", ""}, // idem
		{"01", "Bandeira 01"},
		{"1", "Bandeira 1"}, // sem os zeros à esquerda não acha a Visa
	} {
		if got := nomeBandeira(c.in); got != c.quer {
			t.Errorf("nomeBandeira(%q) = %q, queria %q", c.in, got, c.quer)
		}
	}
}
