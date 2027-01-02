package app

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// REG-01: «acao» e «area» são códigos estáveis, mesmo sem rota casada e na rota que serve a tela.
func TestLogDeAcessoTemAcaoEstavel(t *testing.T) {
	var buf bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(antes)

	nada := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	const id = "11111111-2222-4333-8444-555555555555"
	// recusa antes do roteamento
	recusa := requestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) }))
	recusa.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/vendas/"+id, nil))
	if s := buf.String(); !strings.Contains(s, `acao="GET (sem rota)"`) || !strings.Contains(s, "area=sem_rota") {
		t.Fatalf("429: %s", s)
	}
	if a := areaDaRota("/v1/*"); a != "sem_rota" {
		t.Fatalf("subroteador: %q", a)
	}
	buf.Reset()
	m := chi.NewRouter()
	m.Use(requestLog)
	m.Handle("/*", nada)
	m.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/vendas/"+id, nil))
	if s := buf.String(); !strings.Contains(s, `acao="GET /*"`) || !strings.Contains(s, "area=tela") {
		t.Fatalf("tela: %s", s)
	}
}
