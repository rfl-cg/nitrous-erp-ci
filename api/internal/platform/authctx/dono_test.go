package authctx

import (
	"testing"

	"github.com/google/uuid"
)

func TestDonoID(t *testing.T) {
	u, criador := uuid.New(), uuid.New()
	casos := []struct {
		nome string
		p    Principal
		want uuid.UUID
	}{
		{"usuário", Principal{Tipo: "usuario", UserID: u, LojasDe: u}, u},
		{"oauth", Principal{Tipo: "oauth", UserID: u, LojasDe: u}, u},
		{"chave de API", Principal{Tipo: "chave_api", APIKeyID: uuid.New(), LojasDe: criador}, criador},
		{"contador", Principal{Tipo: "contador", ContadorID: uuid.New()}, uuid.Nil},
	}
	for _, c := range casos {
		if got := c.p.DonoID(); got != c.want {
			t.Errorf("%s: DonoID = %s, esperava %s", c.nome, got, c.want)
		}
	}
}
