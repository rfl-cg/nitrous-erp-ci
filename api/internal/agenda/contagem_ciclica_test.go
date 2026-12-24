package agenda

import "testing"

func TestResumoRodadaCiclica(t *testing.T) {
	casos := []struct {
		a, b, c int
		quer    string
	}{
		{0, 0, 0, "Contar 0 itens"},
		{1, 0, 0, "Contar 1 item da curva A"},
		{25, 0, 0, "Contar 25 itens da curva A"},
		{0, 3, 0, "Contar 3 itens da curva B"},
		{0, 0, 1, "Contar 1 item da curva C"},
		{10, 5, 0, "Contar 15 itens das curvas A e B"},
		{10, 0, 5, "Contar 15 itens das curvas A e C"},
		{0, 4, 6, "Contar 10 itens das curvas B e C"},
		{10, 5, 2, "Contar 17 itens das curvas A, B e C"},
		{1, 1, 1, "Contar 3 itens das curvas A, B e C"},
		{1, 1, 0, "Contar 2 itens das curvas A e B"},
	}
	for _, c := range casos {
		if got := ResumoRodadaCiclica(c.a, c.b, c.c); got != c.quer {
			t.Errorf("ResumoRodadaCiclica(%d,%d,%d) = %q, quer %q", c.a, c.b, c.c, got, c.quer)
		}
	}
}
