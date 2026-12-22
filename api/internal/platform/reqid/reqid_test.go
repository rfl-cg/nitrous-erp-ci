package reqid_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nitrous/api/internal/platform/reqid"
)

func TestValido(t *testing.T) {
	for id, quer := range map[string]bool{"abc-1.2_x": true, strings.Repeat("a", 64): true, "": false, strings.Repeat("a", 65): false, "a b": false, "a\n": false} {
		if reqid.Valido(id) != quer {
			t.Errorf("Valido(%q) != %v", id, quer)
		}
	}
}

func TestMiddlewareEDe(t *testing.T) {
	var visto string
	h := reqid.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visto = reqid.De(r.Context()) }))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set(reqid.Cabecalho, "cli-1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if visto != "cli-1" || w.Header().Get(reqid.Cabecalho) != "cli-1" {
		t.Fatalf("id %q, cabeçalho %q", visto, w.Header().Get(reqid.Cabecalho))
	}
}

func TestProblema(t *testing.T) {
	w := httptest.NewRecorder()
	w.Header().Set(reqid.Cabecalho, "p-1")
	reqid.Problema(w, 429, "espere")
	var c map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &c)
	if w.Code != 429 || c[reqid.Campo] != "p-1" || c["detail"] != "espere" || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("%d %v", w.Code, c)
	}
}
