package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/observ"
)

func TestConfigObservabilidadeWebPublica(t *testing.T) {
	t.Setenv("NITROUS_SENTRY_DSN", "https://chave-api@api.ingest.sentry.io/3")
	t.Setenv("NITROUS_SENTRY_WEB_DSN", "")
	t.Setenv("NITROUS_SENTRY_ENV", "")
	t.Setenv("NITROUS_SENTRY_RELEASE", "")
	t.Setenv("NITROUS_SENTRY_WEB_TRACES_SAMPLE_RATE", "")
	t.Setenv("NITROUS_SENTRY_WEB_REPLAYS_ON_ERROR_SAMPLE_RATE", "")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>Nitrous</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	consultar := func(esperada observ.ConfigWebObservabilidade, conexao string) {
		t.Helper()
		a := New(config.Config{Env: "test", WebDir: dir}, &db.DB{})
		w := httptest.NewRecorder()
		a.Router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/publico/observabilidade", nil))
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("resposta pública: status %d, cabeçalhos %v", w.Code, w.Header())
		}
		var cfg observ.ConfigWebObservabilidade
		if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil || cfg != esperada {
			t.Fatalf("configuração: %+v, erro %v", cfg, err)
		}
		var campos map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &campos); err != nil || len(campos) != 5 {
			t.Fatalf("campos inesperados: %s", w.Body.String())
		}
		pagina := httptest.NewRecorder()
		a.Router.ServeHTTP(pagina, httptest.NewRequest(http.MethodGet, "/login", nil))
		csp := pagina.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, conexao+";") || strings.Contains(csp, "api.ingest.sentry.io") {
			t.Fatalf("CSP inesperada: %q", csp)
		}
	}
	consultar(observ.ConfigWebObservabilidade{Environment: "test", ReplaysOnErrorRate: 0.1}, "connect-src 'self'")

	t.Setenv("NITROUS_SENTRY_WEB_DSN", "https://chaveweb@web.ingest.sentry.io/4")
	t.Setenv("NITROUS_SENTRY_ENV", "homologacao")
	t.Setenv("NITROUS_SENTRY_RELEASE", "abc123")
	t.Setenv("NITROUS_SENTRY_WEB_TRACES_SAMPLE_RATE", "0.05")
	t.Setenv("NITROUS_SENTRY_WEB_REPLAYS_ON_ERROR_SAMPLE_RATE", "NaN")
	consultar(observ.ConfigWebObservabilidade{
		DSN: "https://chaveweb@web.ingest.sentry.io/4", Environment: "homologacao",
		Release: "abc123", TracesSampleRate: 0.05,
	}, "connect-src 'self' https://web.ingest.sentry.io")
}
