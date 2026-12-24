package financeiro

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// SEG-44: o envio do Pix por e-mail exige cobrar ou editar contas a receber; só «ver» não basta. O Service vem sem banco: a
// conferência de permissão tem de vir antes de qualquer consulta (se vier depois, o teste quebra no s.db).
func TestEnviarPixExigeCobrarOuEditar(t *testing.T) {
	casos := []struct {
		nome  string
		perms []string
	}{
		{"só vê contas a receber", []string{"financeiro.receber.ver"}},
		{"só vê e baixa", []string{"financeiro.receber.ver", "financeiro.baixar"}},
		{"edita contas a pagar", []string{"financeiro.receber.ver", "financeiro.pagar.editar"}},
		{"sem nenhuma", nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ctx := authctx.With(context.Background(), authctx.Principal{Perms: c.perms})
			var s Service
			_, err := s.EnviarPix(ctx, uuid.New(), EnvioPixInput{})
			e, ok := apperr.As(err)
			if !ok || e.Kind != apperr.KindForbidden {
				t.Fatalf("esperava 403 (proibido), veio %v", err)
			}
		})
	}
}
