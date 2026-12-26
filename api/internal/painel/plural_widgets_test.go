package painel

import "testing"

// UX-66: «1 título em aberto» no singular; com 0 ou vários, o texto de sempre.
func TestDetalheTitulosAbertosPlural(t *testing.T) {
	casos := []struct {
		n    int
		quer string
	}{
		{1, "1 título em aberto · R$ 10,00 vencidos"},
		{0, "0 títulos em aberto · R$ 10,00 vencidos"},
		{4, "4 títulos em aberto · R$ 10,00 vencidos"},
	}
	for _, c := range casos {
		if got := detalheTitulosAbertos(c.n, "10.00"); got != c.quer {
			t.Errorf("n=%d: got %q, quer %q", c.n, got, c.quer)
		}
	}
}
