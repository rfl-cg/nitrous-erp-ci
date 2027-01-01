package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-23: o banco corta consulta lenta (503 com Retry-After, conexão volta ao pool), encerra transação parada, deixa
// o trabalho longo pedir prazo maior (db.Prazo) e o limite 0 desliga.
func TestROB23LimitesDoBanco(t *testing.T) {
	h := setup(t) // migrations aplicadas e papel nitrous_sys pronto
	ctx := context.Background()
	urls := dbtest.Ambiente()
	abrir := func(l db.Limites) *db.DB {
		d, err := db.Open(ctx, urls.App, urls.Sys, l)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		return d
	}

	t.Run("consulta lenta vira 503 e a conexão volta ao pool", func(t *testing.T) {
		d := abrir(db.Limites{Statement: time.Second})
		err := d.SysTx(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, "SELECT pg_sleep(2)"); return e })
		e, ok := apperr.As(err)
		if !ok || e.Kind != apperr.KindUnavailable || e.Retry <= 0 {
			t.Fatalf("esperava Indisponivel com Retry-After, veio %#v", err)
		}
		var n int
		if err := d.Sys.QueryRow(ctx, "SELECT 1").Scan(&n); err != nil || n != 1 {
			t.Fatalf("o pool deveria seguir usável: %v", err)
		}
	})

	t.Run("transação parada é encerrada pelo banco", func(t *testing.T) {
		d := abrir(db.Limites{IdleTx: time.Second})
		tx, err := d.Sys.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		var pid int
		if err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			t.Fatal(err)
		}
		// Espera o banco encerrar a sessão (olhando de outra conexão: um comando dentro da transação zeraria a contagem do tempo parado).
		dbtest.Esperar(t, func() bool {
			var n int
			if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE pid = $1`, pid).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n == 0
		}, 15*time.Second, func() string { return "o banco não encerrou a transação parada além do limite de 1 s" }, 50*time.Millisecond)
		if _, err := tx.Exec(ctx, "SELECT 1"); err == nil {
			t.Fatal("a transação parada por mais que o limite deveria ter sido encerrada")
		}
	})

	t.Run("Prazo dá mais tempo ao trabalho longo", func(t *testing.T) {
		d := abrir(db.Limites{Statement: time.Second})
		err := d.SysTx(ctx, func(tx pgx.Tx) error {
			if err := db.Prazo(ctx, tx, 10*time.Second, 0); err != nil {
				return err
			}
			_, e := tx.Exec(ctx, "SELECT pg_sleep(2)")
			return e
		})
		if err != nil {
			t.Fatalf("com o prazo maior a consulta devia passar: %v", err)
		}
	})

	t.Run("zero desliga e o padrão vem do LimitesPadrao", func(t *testing.T) {
		mostrar := func(d *db.DB, nome string) string {
			var v string
			if err := d.Sys.QueryRow(ctx, "SELECT current_setting($1)", nome).Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		off := abrir(db.LimitesEmSegundos(0, 0, 0))
		if v := mostrar(off, "statement_timeout"); v != "0" {
			t.Errorf("statement_timeout com 0 = %q, esperava 0 (desligado)", v)
		}
		pad := abrir(db.LimitesPadrao())
		if v := mostrar(pad, "statement_timeout"); v != "1min" {
			t.Errorf("statement_timeout padrão = %q, esperava 1min", v)
		}
		if v := mostrar(pad, "lock_timeout"); v != "15s" {
			t.Errorf("lock_timeout padrão = %q, esperava 15s", v)
		}
	})
}
