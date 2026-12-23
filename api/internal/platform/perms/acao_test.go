package perms

import (
	"testing"

	"github.com/google/uuid"
)

func TestCriarOuEditar(t *testing.T) {
	casos := []struct {
		prefixo string
		id      uuid.UUID
		want    string
	}{
		{"estoque.auxiliares", uuid.Nil, "estoque.auxiliares.criar"},
		{"estoque.auxiliares", uuid.New(), "estoque.auxiliares.editar"},
		{"financeiro.auxiliares", uuid.Nil, "financeiro.auxiliares.criar"},
		{"itens.auxiliares", uuid.New(), "itens.auxiliares.editar"},
		{"vendas.auxiliares", uuid.Nil, "vendas.auxiliares.criar"},
	}
	for _, c := range casos {
		if got := CriarOuEditar(c.prefixo, c.id); got != c.want {
			t.Errorf("CriarOuEditar(%q, %v) = %q, quer %q", c.prefixo, c.id, got, c.want)
		}
	}
}
