package canais

import (
	"strings"
	"testing"
	"time"
)

// UX-66: a lista de separação diz «1 pacote», «1 unidade» e «1 linha» quando é um só; o resto não muda.
func TestTextosSeparacaoPlural(t *testing.T) {
	em := time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)
	um := ListaSeparacao{GeradaEm: em, Pacotes: make([]PacoteSeparacao, 1), TotalUnidades: 1}
	varios := ListaSeparacao{GeradaEm: em, Pacotes: make([]PacoteSeparacao, 3), TotalUnidades: 7}
	if got := textoGeradaSeparacao(um); !strings.HasSuffix(got, " · 1 pacote · 1 unidade") {
		t.Errorf("singular: %q", got)
	}
	if got := textoGeradaSeparacao(varios); !strings.HasSuffix(got, " · 3 pacotes · 7 unidades") {
		t.Errorf("plural: %q", got)
	}
	if got, quer := textoSemVinculoSeparacao(1), "1 linha sem produto vinculado ao anúncio (marcadas com *): confira o produto pelo título."; got != quer {
		t.Errorf("got %q, quer %q", got, quer)
	}
	if got, quer := textoSemVinculoSeparacao(4), "4 linhas sem produto vinculado ao anúncio (marcadas com *): confira o produto pelo título."; got != quer {
		t.Errorf("got %q, quer %q", got, quer)
	}
}

// UX-67: o aviso de ressincronização escreve «1 anúncio».
func TestTextoRessincronizacaoPlural(t *testing.T) {
	casos := []struct {
		n    int
		quer string
	}{
		{1, "Ressincronização pedida: 1 anúncio na fila de estoque e preço."},
		{0, "Ressincronização pedida: 0 anúncios na fila de estoque e preço."},
		{2, "Ressincronização pedida: 2 anúncios na fila de estoque e preço."},
	}
	for _, c := range casos {
		if got := textoRessincronizacao(c.n); got != c.quer {
			t.Errorf("n=%d: got %q, quer %q", c.n, got, c.quer)
		}
	}
}
