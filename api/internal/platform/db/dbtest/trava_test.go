package dbtest

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestTravarDetectaSessaoEncerrada(t *testing.T) {
	url := Exigir(t).Admin
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const filho = "NITROUS_I17_ENCERRAR_TRAVA"
	if os.Getenv(filho) == "1" {
		Travar(t, url)
		admin, err := pgx.Connect(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		defer admin.Close(ctx)
		var encerrou bool
		err = admin.QueryRow(ctx, "SELECT pg_terminate_backend($1, 5000)", int32(travaConn.PgConn().PID())).Scan(&encerrou)
		if err != nil || !encerrou {
			t.Fatalf("encerrar sessão de teste: %v (%t)", err, encerrou)
		}
		Travar(t, url)
		return
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTravarDetectaSessaoEncerrada$")
	cmd.Env = append(os.Environ(), filho+"=1")
	saida, err := cmd.CombinedOutput()
	var falha *exec.ExitError
	if !errors.As(err, &falha) || falha.ExitCode() != 1 || !strings.Contains(string(saida), "conexão da trava do banco de teste perdida") {
		t.Fatalf("esperava falha por perda da trava: %v\n%s", err, saida)
	}
}
