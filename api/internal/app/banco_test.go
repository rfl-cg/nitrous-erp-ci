package app_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Dois processos usam a mesma URL. O segundo precisa parar antes do TRUNCATE
// do setup, enquanto a sessão aberta pelo primeiro ainda está em uso.
func TestI17BancoEmUsoPreservaSessao(t *testing.T) {
	const processoConcorrente = "NITROUS_I17_PROCESSO_CONCORRENTE"
	if os.Getenv(processoConcorrente) == "1" {
		setup(t)
		return
	}

	h := setup(t)
	cadastro := h.anon().do(http.MethodPost, "/v1/auth/cadastro?modo=token", map[string]any{
		"empresa": "I17", "nome": "Admin I17", "email": "i17@nitrous.test", "senha": "senha-forte-123",
	})
	expect(t, cadastro, http.StatusOK)
	c := &client{h: h, token: cadastro.M()["access_token"].(string)}
	expect(t, c.do(http.MethodGet, "/v1/auth/me", nil), http.StatusOK)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestI17BancoEmUsoPreservaSessao$")
	cmd.Env = append(os.Environ(), processoConcorrente+"=1")
	saida, err := cmd.CombinedOutput()

	expect(t, c.do(http.MethodGet, "/v1/auth/me", nil), http.StatusOK)
	var falha *exec.ExitError
	if !errors.As(err, &falha) || falha.ExitCode() != 1 ||
		!strings.Contains(string(saida), "já está em uso por outra execução de testes") {
		t.Fatalf("esperava erro de banco de teste em uso, veio %v:\n%s", err, saida)
	}
}
