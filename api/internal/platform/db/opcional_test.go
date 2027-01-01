package db

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-51: sem linha não é erro (valor zero, achou = false); qualquer outro erro volta ao chamador.
func TestOpcionalSemBanco(t *testing.T) {
	boom := errors.New("boom")
	n := 5
	if achou, err := Opcional(dbtest.Linha{}, &n); !achou || err != nil || n != 5 {
		t.Fatalf("linha achada: achou=%v err=%v n=%d", achou, err, n)
	}
	if achou, err := Opcional(dbtest.Linha{Erro: pgx.ErrNoRows}, &n); achou || err != nil {
		t.Fatalf("sem linha: achou=%v err=%v", achou, err)
	}
	if achou, err := Opcional(dbtest.Linha{Erro: errors.Join(pgx.ErrNoRows, boom)}, &n); achou || err != nil {
		t.Fatalf("ErrNoRows embrulhado também é «sem linha»: achou=%v err=%v", achou, err)
	}
	for _, e := range []error{boom, context.Canceled, context.DeadlineExceeded} {
		if achou, err := Opcional(dbtest.Linha{Erro: e}, &n); achou || !errors.Is(err, e) {
			t.Fatalf("erro %v deveria voltar: achou=%v err=%v", e, achou, err)
		}
	}
}

// ROB-51, com banco: linha achada, sem linha, contexto cancelado e coluna inexistente (a mesma leitura que antes caía em `_ =`).
func TestOpcionalComBanco(t *testing.T) {
	url := dbtest.Ambiente().App
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	var v int
	if achou, err := Opcional(pool.QueryRow(ctx, `SELECT 7`), &v); !achou || err != nil || v != 7 {
		t.Fatalf("linha achada: achou=%v err=%v v=%d", achou, err, v)
	}
	v = 0
	if achou, err := Opcional(pool.QueryRow(ctx, `SELECT 7 WHERE false`), &v); achou || err != nil || v != 0 {
		t.Fatalf("sem linha: achou=%v err=%v v=%d", achou, err, v)
	}
	cancelado, cancela := context.WithCancel(ctx)
	cancela()
	if achou, err := Opcional(pool.QueryRow(cancelado, `SELECT 7`), &v); achou || !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto cancelado deveria voltar como erro: achou=%v err=%v", achou, err)
	}
	if achou, err := Opcional(pool.QueryRow(ctx, `SELECT coluna_que_nao_existe FROM pg_class LIMIT 1`), &v); achou || err == nil || errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("coluna inexistente deveria voltar como erro: achou=%v err=%v", achou, err)
	}
	// dentro de uma transação abortada (25P02) a leitura seguinte também é erro, não «sem linha»
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT coluna_que_nao_existe FROM pg_class`); err == nil {
		t.Fatal("a consulta inválida deveria falhar")
	}
	if achou, err := Opcional(tx.QueryRow(ctx, `SELECT 7`), &v); achou || err == nil || errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("transação abortada deveria voltar como erro: achou=%v err=%v", achou, err)
	}
}
