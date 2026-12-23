// Package dbtest reúne o que os testes de integração compartilham ao usar o Postgres.
package dbtest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// chaveTrava é o id da trava consultiva que marca "uma suíte de testes está usando este banco".
const chaveTrava = 7170001

var (
	travaMu   sync.Mutex
	travaURL  string
	travaConn *pgx.Conn // fica aberta até o processo de teste acabar: fechar a conexão libera a trava
)

// Travar reserva o banco para este processo antes das migrations e dos resets.
// A trava é consultiva: os processos de teste que preparam o banco precisam
// chamá-la antes de executar TRUNCATE tenants CASCADE.
func Travar(t testing.TB, adminURL string) {
	t.Helper()
	travaMu.Lock()
	defer travaMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if travaConn != nil {
		if travaURL != adminURL {
			t.Fatal("o processo de teste precisa manter a mesma conexão de trava e o mesmo banco")
		}
		if err := travaConn.Ping(ctx); err != nil {
			t.Fatalf("conexão da trava do banco de teste perdida: %v", err)
		}
		return
	}
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		t.Fatalf("URL do banco de teste: %v", err)
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("conectar ao banco de teste: %v", err)
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, chaveTrava).Scan(&ok); err != nil {
		conn.Close(ctx)
		t.Fatalf("trava do banco de teste: %v", err)
	}
	if !ok {
		conn.Close(ctx)
		t.Fatalf("o banco de teste %q já está em uso por outra execução de testes: cada execução precisa do próprio banco "+
			"(NITROUS_TEST_DB=nitrous_test_<nome>)", cfg.Database)
	}
	travaConn = conn
	travaURL = adminURL
}
