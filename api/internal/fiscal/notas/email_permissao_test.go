package notas

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// SEG-45: enviar a nota por e-mail exige emitir ou editar notas; só «ver» não basta. O Service vem sem banco: a conferência de
// permissão tem de vir antes de qualquer consulta ou envio.
func TestEnviarEmailNotaExigeEmitirOuEditar(t *testing.T) {
	casos := []struct {
		nome   string
		perms  []string
		barrou bool
	}{
		{"só vê notas", []string{"fiscal.notas.ver"}, true},
		{"vê e cria notas", []string{"fiscal.notas.ver", "fiscal.notas.criar"}, true},
		{"emite a NFS-e, não a NF-e", []string{"fiscal.notas.ver", "fiscal.nfse.emitir"}, true},
		{"sem nenhuma", nil, true},
		{"emite notas", []string{"fiscal.notas.ver", "fiscal.notas.emitir"}, false},
		{"edita notas", []string{"fiscal.notas.ver", "fiscal.notas.editar"}, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ctx := authctx.With(context.Background(), authctx.Principal{Perms: c.perms})
			var s Service
			_, err := s.EnviarEmail(ctx, 55, uuid.New(), EnvioEmailInput{Para: "cliente@nitrous.test"})
			e, ok := apperr.As(err)
			proibido := ok && e.Kind == apperr.KindForbidden
			if c.barrou && !proibido {
				t.Fatalf("esperava 403 (proibido), veio %v", err)
			}
			if !c.barrou && proibido {
				t.Fatalf("a permissão devia bastar, veio 403: %v", err)
			}
		})
	}
}
