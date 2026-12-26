package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNosniffEmTodaResposta(t *testing.T) {
	h := Nosniff(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/falha" {
			http.Error(w, "x", 500)
		}
	}))
	for _, p := range []string{"/v1/clientes", "/v1/falha", "/mcp", "/healthz"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s sem nosniff: %v", p, w.Header())
		}
		if w.Header().Get("X-Permitted-Cross-Domain-Policies") != "none" {
			t.Errorf("%s sem X-Permitted-Cross-Domain-Policies: none: %v", p, w.Header())
		}
	}
}

func TestHSTSComSubdominiosSemPreload(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	for _, p := range []string{"/v1/x", "/mcp", "/qualquer"} {
		w := httptest.NewRecorder()
		HSTS(true)(ok).ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		v := w.Header().Get("Strict-Transport-Security")
		if !strings.Contains(v, "includeSubDomains") || strings.Contains(v, "preload") || !strings.Contains(v, "max-age=31536000") {
			t.Errorf("%s: HSTS %q", p, v)
		}
	}
	w := httptest.NewRecorder()
	HSTS(false)(ok).ServeHTTP(w, httptest.NewRequest("GET", "/v1/x", nil))
	if w.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS ligado sem pedir")
	}
}

func TestSemCache(t *testing.T) {
	casos := []struct {
		nome    string
		status  int
		proprio string // cabeçalho que o handler define; vazio = não define
		quer    string
	}{
		{"json autenticado", 200, "", CacheNunca},
		{"erro 4xx", 403, "", CacheNunca},
		{"erro 5xx", 500, "", CacheNunca},
		{"miniatura do campo", 200, "private, max-age=2592000, immutable", "private, max-age=2592000, immutable"},
		{"miniatura 304", 304, "private, max-age=2592000, immutable", "private, max-age=2592000, immutable"},
		{"feed iCal", 200, "private, max-age=300", "private, max-age=300"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			h := SemCache(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if c.proprio != "" {
					w.Header().Set("Cache-Control", c.proprio)
				}
				w.WriteHeader(c.status)
			}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/clientes", nil))
			if got := rec.Header().Get("Cache-Control"); got != c.quer {
				t.Fatalf("Cache-Control = %q, quer %q", got, c.quer)
			}
		})
	}
}
