package db_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// DUP-148, com banco de verdade: `fn` com erro desfaz só o savepoint (a transação de fora continua e comita o resto), o erro do
// SQL (que aborta a transação, 25P02) é desfeito pelo rollback do savepoint, e o contexto de empresa (RLS) vale dentro dele.
func TestComSavepointNoBanco(t *testing.T) {
	ctx := context.Background()
	urls := dbtest.Ambiente()
	admin, appURL := urls.Admin, urls.App
	dbtest.Travar(t, admin)
	if err := db.Migrate(ctx, admin, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	d, err := db.Open(ctx, appURL, admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)

	empresa := uuid.New()
	ctxEmpresa := authctx.With(ctx, authctx.Principal{TenantID: empresa, UserID: uuid.New()})
	linhas := func(t *testing.T, tx pgx.Tx) []int {
		t.Helper()
		rows, err := tx.Query(ctx, `SELECT n FROM sp_teste ORDER BY n`)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[int])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	err = d.Tx(ctxEmpresa, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE sp_teste (n int PRIMARY KEY) ON COMMIT DROP`); err != nil {
			return err
		}
		inserir := func(n int) func(pgx.Tx) error {
			return func(sp pgx.Tx) error { _, err := sp.Exec(ctx, `INSERT INTO sp_teste VALUES ($1)`, n); return err }
		}
		// linha 1 e 3 gravam; a 2 falha por regra de negócio e a 4 por erro de SQL (chave repetida aborta a transação)
		erros := map[int]error{}
		for _, n := range []int{1, 2, 3, 4} {
			erros[n] = db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
				if err := inserir(n)(sp); err != nil {
					return err
				}
				switch n {
				case 2:
					return apperr.InvalidMsg("linha 2 inválida")
				case 4:
					_, err := sp.Exec(ctx, `INSERT INTO sp_teste VALUES (1)`) // duplicada
					return err
				}
				return nil
			})
		}
		if erros[1] != nil || erros[3] != nil {
			t.Errorf("linhas boas falharam: %v %v", erros[1], erros[3])
		}
		if ae, ok := apperr.As(erros[2]); !ok || ae.Error() != "linha 2 inválida" || db.FalhaDoSavepoint(erros[2]) {
			t.Errorf("linha 2: %v", erros[2])
		}
		if erros[4] == nil || db.FalhaDoSavepoint(erros[4]) {
			t.Errorf("linha 4 deveria falhar como erro de SQL comum: %v", erros[4])
		}
		// a transação de fora continua usável (25P02 foi desfeito) e só as linhas boas ficaram
		if got := linhas(t, tx); len(got) != 2 || got[0] != 1 || got[1] != 3 {
			t.Errorf("linhas gravadas = %v, queria [1 3]", got)
		}
		// RLS: o contexto da empresa vale dentro do savepoint
		return db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
			var t uuid.UUID
			if err := sp.QueryRow(ctx, `SELECT app_tenant()`).Scan(&t); err != nil {
				return err
			}
			if t != empresa {
				return apperr.InvalidMsg("o contexto de empresa se perdeu no savepoint: " + t.String())
			}
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}
