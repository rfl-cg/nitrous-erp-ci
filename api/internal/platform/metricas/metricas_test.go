package metricas

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerDesligadoSemToken(t *testing.T) {
	r := httptest.NewRecorder()
	Handler("").ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	if r.Code != http.StatusNotFound {
		t.Fatalf("sem token configurado devia ser 404, veio %d", r.Code)
	}
}

func TestHandlerExigeToken(t *testing.T) {
	Registrar("teste", func(e *Escritor) {
		e.Contador("nitrous_teste_total", "teste", 3, "motivo", "x")
		e.Medidor("nitrous_teste_fila", "teste", 2)
		h := NovoHist(0.001, 0.01)
		h.Observar(500_000)
		h.Observar(5_000_000)
		h.Observar(50_000_000)
		h.Escrever(e, "nitrous_teste_segundos", "teste", "modulo", "vendas")
	})
	t.Cleanup(func() { Registrar("teste", nil) })
	for _, auth := range []string{"", "Bearer errado", "Basic abc"} {
		req := httptest.NewRequest("GET", "/metrics", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		r := httptest.NewRecorder()
		Handler("segredo").ServeHTTP(r, req)
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("%q devia ser 401, veio %d", auth, r.Code)
		}
	}
	req := httptest.NewRequest("GET", "/metrics", nil)
	req.Header.Set("Authorization", "Bearer segredo")
	r := httptest.NewRecorder()
	Handler("segredo").ServeHTTP(r, req)
	corpo := r.Body.String()
	for _, quer := range []string{`nitrous_teste_total{motivo="x"} 3`, "nitrous_teste_fila 2", `nitrous_teste_segundos_bucket{modulo="vendas",le="0.001"} 1`,
		`nitrous_teste_segundos_bucket{modulo="vendas",le="0.01"} 2`, `nitrous_teste_segundos_bucket{modulo="vendas",le="+Inf"} 3`, `nitrous_teste_segundos_count{modulo="vendas"} 3`} {
		if !strings.Contains(corpo, quer) {
			t.Errorf("falta %q em:\n%s", quer, corpo)
		}
	}
	for _, proibido := range []string{"usuario_id", "tenant_id"} {
		if strings.Contains(corpo, proibido) {
			t.Errorf("rótulo proibido %s", proibido)
		}
	}
}
