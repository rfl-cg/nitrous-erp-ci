package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// As rotas públicas do cadastro com plano e cupom já nascem com limite por IP.
func TestLimiteIPRotasPublicasDoCadastroComPlano(t *testing.T) {
	for _, c := range []struct{ metodo, caminho, quer string }{
		{http.MethodGet, "/v1/auth/planos", "auth-leve"},
		{http.MethodPost, "/v1/auth/cupom", "cupom"},
	} {
		if g := grupoLimitadoPorIP(httptest.NewRequest(c.metodo, c.caminho, nil)); g != c.quer {
			t.Errorf("%s %s: grupo %q, esperado %q", c.metodo, c.caminho, g, c.quer)
		}
	}
}
