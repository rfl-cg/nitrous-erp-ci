package db

import "testing"

// TestEhIdentificador é a tabela da regra única de nome de tabela, coluna ou função que entra concatenado no SQL (DUP-163).
// Vale para os três chamadores: db.RegistrarEntidade, segredo.Registrar e sincronia.ConferirLeitura.
func TestEhIdentificador(t *testing.T) {
	casos := []struct {
		s    string
		quer bool
	}{
		{"tabela", true},
		{"_x", true},
		{"a1_b2", true},
		{"app_xact_mais_antiga", true},
		{"Tabela", false},
		{"a.b", false},
		{"a b", false},
		{"1a", false},
		{"a-b", false},
		{"", false},
		{"a;drop", false},
		{"a\n", false},
		{"ação", false},
	}
	for _, c := range casos {
		if got := EhIdentificador(c.s); got != c.quer {
			t.Errorf("EhIdentificador(%q) = %v, queria %v", c.s, got, c.quer)
		}
	}
}
