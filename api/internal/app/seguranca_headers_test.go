package app_test

import "testing"

// nosniff vale para toda resposta: sucesso, erro de negócio, 401 e rota inexistente.
func TestNosniffNaAPI(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Nosniff Ltda")
	for _, c := range []struct {
		cli  *client
		path string
	}{{a, "/v1/clientes"}, {a, "/v1/nao-existe"}, {h.anon(), "/v1/clientes"}, {h.anon(), "/healthz"}} {
		r := c.cli.do("GET", c.path, nil)
		if got := r.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s (%d): X-Content-Type-Options %q", c.path, r.Status, got)
		}
	}
}

// SEG-21: resposta autenticada da API sai com no-store (também erro e /v1/auth/*); healthz (fora de /v1) não muda.
func TestSemCacheNaAPI(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("SemCache Ltda")
	for _, c := range []struct {
		cli  *client
		path string
		quer string
	}{
		{a, "/v1/clientes", "private, no-store"},
		{a, "/v1/nao-existe", "private, no-store"},
		{h.anon(), "/v1/clientes", "private, no-store"},
		{a, "/v1/auth/me", "private, no-store"},
		{h.anon(), "/healthz", ""},
	} {
		r := c.cli.do("GET", c.path, nil)
		if got := r.Header.Get("Cache-Control"); got != c.quer {
			t.Errorf("%s (%d): Cache-Control %q, quer %q", c.path, r.Status, got, c.quer)
		}
	}
}
