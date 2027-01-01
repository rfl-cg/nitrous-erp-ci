package perms

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

func eKind(t *testing.T, err error, kind apperr.Kind, msg string) {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) || e.Kind != kind || e.Msg != msg {
		t.Fatalf("erro = %#v, quer tipo %v com %q", err, kind, msg)
	}
}

func TestPrincipal(t *testing.T) {
	_, err := Principal(context.Background())
	eKind(t, err, apperr.KindUnauthorized, "Faça login para continuar.")

	ctx := authctx.With(context.Background(), authctx.Principal{Nome: "Ana"})
	p, err := Principal(ctx)
	if err != nil || p.Nome != "Ana" {
		t.Fatalf("Principal = %+v, %v", p, err)
	}
	if err := Require(context.Background(), "x"); err == nil {
		t.Fatal("Require sem principal deveria falhar")
	} else {
		eKind(t, err, apperr.KindUnauthorized, "Faça login para continuar.")
	}
}

func TestPrincipalUsuario(t *testing.T) {
	_, err := PrincipalUsuario(context.Background())
	eKind(t, err, apperr.KindUnauthorized, "Faça login para continuar.")

	_, err = PrincipalUsuario(authctx.With(context.Background(), authctx.Principal{}))
	eKind(t, err, apperr.KindUnauthorized, "Faça login para continuar.")

	id := uuid.New()
	p, err := PrincipalUsuario(authctx.With(context.Background(), authctx.Principal{UserID: id}))
	if err != nil || p.UserID != id {
		t.Fatalf("PrincipalUsuario = %+v, %v", p, err)
	}
}

func TestDono(t *testing.T) {
	const quando = "Os avisos pertencem ao usuário conectado."
	_, _, err := Dono(context.Background(), quando)
	eKind(t, err, apperr.KindUnauthorized, "Faça login para continuar.")

	_, _, err = Dono(authctx.With(context.Background(), authctx.Principal{}), quando)
	eKind(t, err, apperr.KindForbidden, quando)

	user, criador := uuid.New(), uuid.New()
	_, dono, err := Dono(authctx.With(context.Background(), authctx.Principal{UserID: user}), quando)
	if err != nil || dono != user {
		t.Fatalf("usuário: dono = %v, %v", dono, err)
	}
	// Chave de API: o dono é o criador (LojasDe), mesmo que haja UserID.
	_, dono, err = Dono(authctx.With(context.Background(), authctx.Principal{Tipo: "api", LojasDe: criador, UserID: user}), quando)
	if err != nil || dono != criador {
		t.Fatalf("chave de API: dono = %v, %v", dono, err)
	}
}
