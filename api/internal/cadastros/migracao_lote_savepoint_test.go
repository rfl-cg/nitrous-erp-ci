package cadastros

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"nitrous/api/internal/platform/db"
)

// DUP-148: o `enviar` do lote de migração mantém o savepoint em SQL (uma ida só ao banco) e, se o envio falhar, o desfazer não
// pode mais ser calado: o erro do envio e os do ROLLBACK TO/RELEASE saem juntos.
type txEnvioFalso struct {
	pgx.Tx
	execs  []string
	errExe map[string]error // por prefixo do SQL
	lote   batchFalho
}

func (t *txEnvioFalso) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return t.lote }
func (t *txEnvioFalso) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	t.execs = append(t.execs, sql)
	for p, e := range t.errExe {
		if strings.HasPrefix(sql, p) {
			return pgconn.CommandTag{}, e
		}
	}
	return pgconn.CommandTag{}, nil
}

type batchFalho struct {
	pgx.BatchResults
	erro error
}

func (b batchFalho) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, b.erro }
func (b batchFalho) Close() error                     { return nil }

func TestEnviarNaoCalaOErroDoDesfazer(t *testing.T) {
	cs := []comando{{sql: "UPDATE x SET a = 1"}}
	envio := errors.New("violação de chave")
	t.Run("desfazer funciona: só o erro do envio", func(t *testing.T) {
		tx := &txEnvioFalso{lote: batchFalho{erro: envio}}
		err := enviar(context.Background(), tx, cs)
		if !errors.Is(err, envio) || db.FalhaDoSavepoint(err) {
			t.Fatalf("err = %v", err)
		}
		if len(tx.execs) != 2 || !strings.HasPrefix(tx.execs[0], "ROLLBACK TO SAVEPOINT") || !strings.HasPrefix(tx.execs[1], "RELEASE SAVEPOINT") {
			t.Errorf("execs = %v", tx.execs)
		}
	})
	t.Run("desfazer falha: os dois erros", func(t *testing.T) {
		rb, rel := errors.New("rollback caiu"), errors.New("release caiu")
		tx := &txEnvioFalso{lote: batchFalho{erro: envio}, errExe: map[string]error{"ROLLBACK TO": rb, "RELEASE": rel}}
		err := enviar(context.Background(), tx, cs)
		if !errors.Is(err, envio) || !errors.Is(err, rb) || !errors.Is(err, rel) || !db.FalhaDoSavepoint(err) {
			t.Fatalf("faltou algum dos erros: %v", err)
		}
	})
	t.Run("sem erro de envio: nada de desfazer", func(t *testing.T) {
		tx := &txEnvioFalso{}
		if err := enviar(context.Background(), tx, cs); err != nil || len(tx.execs) != 0 {
			t.Fatalf("err = %v, execs = %v", err, tx.execs)
		}
	})
}
