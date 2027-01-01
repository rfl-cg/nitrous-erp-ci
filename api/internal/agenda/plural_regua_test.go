package agenda

import "testing"

// UX-67: a régua de cobrança escreve «1 lembrete» e «1 dia antes|depois»; os dois números são independentes.
func TestReguaCobrancaPlural(t *testing.T) {
	casos := []struct{ got, quer string }{
		{tituloRegua(1), "Régua de cobrança: 1 lembrete"},
		{tituloRegua(0), "Régua de cobrança: 0 lembretes"},
		{tituloRegua(2), "Régua de cobrança: 2 lembretes"},
		{quandoPassoRegua(0), "no dia do vencimento"},
		{quandoPassoRegua(1), "1 dia depois do vencimento"},
		{quandoPassoRegua(5), "5 dias depois do vencimento"},
		{quandoPassoRegua(-1), "1 dia antes do vencimento"},
		{quandoPassoRegua(-3), "3 dias antes do vencimento"},
	}
	for _, c := range casos {
		if c.got != c.quer {
			t.Errorf("got %q, quer %q", c.got, c.quer)
		}
	}
}
