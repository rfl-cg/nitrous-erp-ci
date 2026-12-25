package linkpublico

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPaginaSoTrocaO404DoNavegador(t *testing.T) {
	h := Pagina(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ok") {
			_, _ = w.Write([]byte("arquivo"))
			return
		}
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"x"}`))
	}))
	pedir := func(caminho, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, caminho, nil)
		r.Header.Set("Accept", accept)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	nav := pedir("/v1/publico/pacote-contador/abc", "text/html,application/xhtml+xml")
	if nav.Code != 404 || !strings.Contains(nav.Body.String(), MsgIndisponivel) || strings.Contains(nav.Body.String(), "detail") || !strings.HasPrefix(nav.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("navegador: %d %s", nav.Code, nav.Body)
	}
	for _, c := range [][2]string{{"/v1/publico/pacote-contador/abc", "application/json"}, {"/v1/publico/pedidos/abc", "text/html"}, {"/v1/clientes/abc", "text/html"}} {
		if w := pedir(c[0], c[1]); w.Body.String() != `{"detail":"x"}` {
			t.Errorf("%v não deveria mudar: %s", c, w.Body)
		}
	}
	if w := pedir("/v1/publico/pacote-contador/ok", "text/html"); w.Code != 200 || w.Body.String() != "arquivo" {
		t.Errorf("sucesso mudou: %d %s", w.Code, w.Body)
	}
}
