package app

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLogDeAcessoMascaraOSegredoDoAvisoDoBanco(t *testing.T) {
	segredo := "1.SEGREDO-DO-WEBHOOK"
	for _, p := range []string{
		"/v1/publico/bancos/077/11111111-1111-1111-1111-111111111111/22222222-2222-2222-2222-222222222222/" + segredo,
		"/v1/publico/bancos/077/11111111-1111-1111-1111-111111111111/22222222-2222-2222-2222-222222222222/" + segredo + "/pix",
	} {
		if got := maskPath(p); strings.Contains(got, "SEGREDO") || got != "/v1/publico/bancos/{token}" {
			t.Fatalf("maskPath(%q) = %q", p, got)
		}
	}
	for _, c := range []struct{ p, quer string }{
		{"/v1/publico/pacote-contador/TOKENSECRETO", "/v1/publico/pacote-contador/{token}"},
		{"/v1/publico/pedidos/TOKENSECRETO", "/v1/publico/pedidos/{token}"},
		{"/v1/publico/pedidos/TOKENSECRETO/assinar", "/v1/publico/pedidos/{token}"},
		{"/v1/publico/cotacoes/TOKENSECRETO", "/v1/publico/cotacoes/{token}"},
		{"/v1/publico/notas/TOKENSECRETO/danfe/pdf", "/v1/publico/notas/{token}"},
		{"/v1/publico/algo-novo/TOKENSECRETO", "/v1/publico/algo-novo/{token}"},
		{"/v1/publico/catalogo/TOKENSECRETO/foto/abc", "/v1/publico/catalogo/{token}"},
		{"/catalogo/TOKENSECRETO", "/catalogo/{token}"},
	} {
		if got := maskPath(c.p); got != c.quer || strings.Contains(got, "TOKENSECRETO") {
			t.Fatalf("maskPath(%q) = %q, queria %q", c.p, got, c.quer)
		}
	}
	// a linha de log de verdade não pode trazer o segredo
	var buf bytes.Buffer
	antigo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(antigo)
	h := requestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/publico/pacote-contador/TOKENSECRETO", nil))
	if strings.Contains(buf.String(), "TOKENSECRETO") || !strings.Contains(buf.String(), "/v1/publico/pacote-contador/{token}") {
		t.Fatalf("linha de log: %s", buf.String())
	}
	if got := maskPath("/v1/financeiro/boletos"); got != "/v1/financeiro/boletos" {
		t.Fatalf("rota comum mudou: %q", got)
	}
	// os avisos do banco ficam fora do grupo de limite por IP das rotas públicas
	req := httptest.NewRequest(http.MethodPost, "/v1/publico/bancos/077/a/b/c/pix", nil)
	if g := grupoLimitadoPorIP(req); g != "" {
		t.Fatalf("grupo de limite do aviso: %q", g)
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/publico/consentimento/x", nil)
	if g := grupoLimitadoPorIP(req); g != "publico" {
		t.Fatalf("grupo das rotas públicas: %q", g)
	}
}

func TestLogDeAcessoMascaraOsLinksDasPaginasPublicas(t *testing.T) {
	for _, c := range []struct{ p, quer string }{
		{"/pesquisa/TOKENSECRETO", "/pesquisa/{token}"},
		{"/lead/TOKENSECRETO", "/lead/{token}"},
		{"/v1/publico/leads/TOKENSECRETO", "/v1/publico/leads/{token}"},
		{"/cotacao/TOKENSECRETO", "/cotacao/{token}"},
		{"/p/TOKENSECRETO", "/p/{token}"},
		{"/v1/publico/satisfacao/TOKENSECRETO", "/v1/publico/satisfacao/{token}"},
	} {
		if got := maskPath(c.p); got != c.quer || strings.Contains(got, "TOKENSECRETO") {
			t.Fatalf("maskPath(%q) = %q", c.p, got)
		}
	}
}
