package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// db.FuncionarioDoUsuario: usuário ligado, não ligado, funcionário excluído e usuário de outra empresa (RLS).
func TestFuncionarioDoUsuario(t *testing.T) {
	h := setup(t)
	_, emailA := h.empresa("Func Do Usuario A")
	_, emailB := h.empresa("Func Do Usuario B")
	ctx := context.Background()
	var userA, userB, funcA uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT u.id, f.id FROM users u JOIN funcionarios f ON f.user_id = u.id WHERE u.email = $1`, emailA).Scan(&userA, &funcA); err != nil {
		t.Fatal("administrador sem funcionário ligado:", err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, emailB).Scan(&userB); err != nil {
		t.Fatal(err)
	}
	buscar := func(uid uuid.UUID) (id uuid.UUID, ok bool) {
		t.Helper()
		err := h.comTenant(t, "Func Do Usuario A", func(ctx context.Context, tx pgx.Tx) error {
			var err error
			id, ok, err = db.FuncionarioDoUsuario(ctx, tx, uid)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return id, ok
	}
	if id, ok := buscar(userA); !ok || id != funcA {
		t.Fatalf("usuário ligado: id=%s ok=%v, esperava %s", id, ok, funcA)
	}
	if id, ok := buscar(uuid.New()); ok || id != uuid.Nil {
		t.Fatalf("usuário sem funcionário: id=%s ok=%v", id, ok)
	}
	if _, ok := buscar(uuid.Nil); ok {
		t.Fatal("uuid zerado não pode achar funcionário")
	}
	if _, ok := buscar(userB); ok {
		t.Fatal("o funcionário de outra empresa apareceu (RLS)")
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE funcionarios SET deleted_at = now() WHERE id = $1`, funcA); err != nil {
		t.Fatal(err)
	}
	if _, ok := buscar(userA); ok {
		t.Fatal("funcionário excluído não pode contar como ligado")
	}
}

// acesso.FuncionarioDoPrincipal: sessão (o próprio usuário), chave de API (o criador dela, DonoID), contador e contexto sem principal.
func TestFuncionarioDoPrincipal(t *testing.T) {
	h := setup(t)
	_, emailA := h.empresa("Func Do Principal A")
	ctx := context.Background()
	var userA, funcA uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT u.id, f.id FROM users u JOIN funcionarios f ON f.user_id = u.id WHERE u.email = $1`, emailA).Scan(&userA, &funcA); err != nil {
		t.Fatal("administrador sem funcionário ligado:", err)
	}
	buscar := func(p *authctx.Principal) (id uuid.UUID, ok bool) {
		t.Helper()
		err := h.comTenant(t, "Func Do Principal A", func(c context.Context, tx pgx.Tx) error {
			if p != nil {
				c = authctx.With(c, *p)
			}
			var err error
			id, ok, err = acesso.FuncionarioDoPrincipal(c, tx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return id, ok
	}
	if id, ok := buscar(&authctx.Principal{Tipo: "usuario", UserID: userA}); !ok || id != funcA {
		t.Fatalf("sessão: id=%s ok=%v, esperava %s", id, ok, funcA)
	}
	if id, ok := buscar(&authctx.Principal{Tipo: "chave_api", LojasDe: userA, APIKeyID: uuid.New()}); !ok || id != funcA {
		t.Fatalf("chave de API deve valer pelo criador: id=%s ok=%v", id, ok)
	}
	if _, ok := buscar(&authctx.Principal{Tipo: "contador", ContadorID: uuid.New()}); ok {
		t.Fatal("contador não tem funcionário")
	}
	if _, ok := buscar(&authctx.Principal{Tipo: "usuario", UserID: uuid.New()}); ok {
		t.Fatal("usuário sem funcionário ligado")
	}
	if _, ok := buscar(nil); ok {
		t.Fatal("sem principal não há funcionário")
	}
}
