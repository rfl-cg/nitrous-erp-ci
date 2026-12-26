package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// capturaLog troca o slog padrão por um que escreve em buffer durante o teste.
func capturaLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(antes) })
	return &buf
}

// MCP-32: o agente recebe só a frase; a causa vai uma vez para o log, de qualquer tipo de erro de domínio.
func TestErroRegistraCausa(t *testing.T) {
	causa := errors.New("boom-segredo")
	casos := []struct {
		nome string
		err  error
		msg  string
	}{
		{"inválido", apperr.InvalidCausa("x", causa), "x"},
		{"conflito", &apperr.Error{Kind: apperr.KindConflict, Msg: "conflito", Causa: causa}, "conflito"},
		{"indisponível", &apperr.Error{Kind: apperr.KindUnavailable, Msg: "fora do ar", Causa: causa}, "fora do ar"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			buf := capturaLog(t)
			got := erro(context.Background(), c.err)
			if got.Error() != c.msg {
				t.Fatalf("o agente recebeu %q, quer %q", got, c.msg)
			}
			if n := strings.Count(buf.String(), "boom-segredo"); n != 1 {
				t.Fatalf("a causa apareceu %d vezes no log, quer 1: %s", n, buf)
			}
		})
	}
}

// erroDeFerramenta chama erro uma vez só: a causa não é registrada em dobro.
func TestErroDeFerramentaRegistraCausaUmaVez(t *testing.T) {
	buf := capturaLog(t)
	err := erroDeFerramenta(context.Background(), apperr.InvalidCausa("x", errors.New("boom")))
	if err.Error() != "x" {
		t.Fatalf("erro = %q", err)
	}
	if n := strings.Count(buf.String(), "boom"); n != 1 {
		t.Fatalf("a causa apareceu %d vezes, quer 1: %s", n, buf)
	}
}

func TestErroSemCausaNaoRegistra(t *testing.T) {
	buf := capturaLog(t)
	if got := erro(context.Background(), apperr.InvalidMsg("x")); got.Error() != "x" {
		t.Fatalf("erro = %q", got)
	}
	campos := apperr.Invalid(map[string]string{"nome": "obrigatório"})
	if got := erro(context.Background(), campos); !strings.Contains(got.Error(), "obrigatório") {
		t.Fatalf("erro com campos = %q", got)
	}
	if buf.Len() != 0 {
		t.Fatalf("erro sem causa registrou: %s", buf)
	}
}

// Erro que não é de domínio segue como antes: registra o interno e devolve a frase genérica, sem a causa.
func TestErroInternoSegueComoAntes(t *testing.T) {
	buf := capturaLog(t)
	got := erro(context.Background(), errors.New("pq: falha-interna"))
	if got.Error() != "erro interno ao executar a ação" {
		t.Fatalf("erro = %q", got)
	}
	if !strings.Contains(buf.String(), "mcp: erro interno") || strings.Count(buf.String(), "falha-interna") != 1 {
		t.Fatalf("log = %s", buf)
	}
}
