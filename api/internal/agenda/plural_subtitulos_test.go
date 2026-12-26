package agenda

import "testing"

// UX-66: quantidade 1 vai no singular nos subtítulos da agenda; o resto continua como era.
func TestSubtitulosAgendaPlural(t *testing.T) {
	casos := []struct{ got, quer string }{
		{subtituloEntrega(1, "pronta"), "1 parada · pronta"},
		{subtituloEntrega(0, "separando"), "0 paradas · separando"},
		{subtituloEntrega(3, "em rota"), "3 paradas · em rota"},
		{subtituloRota(1, 1), "1 cliente · 1 visitado"},
		{subtituloRota(5, 0), "5 clientes · 0 visitados"},
		{subtituloRota(5, 2), "5 clientes · 2 visitados"},
		{subtituloSemResposta(1, "R$ 10,00"), "Sem resposta há 1 dia · R$ 10,00"},
		{subtituloSemResposta(7, "R$ 10,00"), "Sem resposta há 7 dias · R$ 10,00"},
	}
	for _, c := range casos {
		if c.got != c.quer {
			t.Errorf("got %q, quer %q", c.got, c.quer)
		}
	}
}
