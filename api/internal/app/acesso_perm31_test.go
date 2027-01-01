package app_test

import (
	"net/http"
	"strings"
	"testing"

	"io"
	"nitrous/api/internal/platform/config"
)

// PERM-31 (permissoes-v2.md §28): as métricas do acesso saem do /metrics, sem empresa nem pessoa em rótulo, e o ponto de coleta fica desligado
// (404) sem o token da plataforma.
func TestAcessoPERM31Metricas(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Metricas Acesso")
	tenant := tenantDe(t, h, email)
	expect(t, c.do("GET", "/v1/grupos-acesso", nil), 200)
	expect(t, c.do("GET", "/v1/auth/me", nil), 200)

	resp, err := http.Get(h.srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("sem NITROUS_METRICAS_TOKEN o /metrics devia ser 404, veio %d", resp.StatusCode)
	}

	h2 := setupCfg(t, func(c *config.Config) { c.MetricasToken = "coleta-teste" })
	admin, _ := h2.empresa("Coleta com token")
	comum, _ := usuarioNoGrupo(t, h2, admin, "Visitante", []string{"cadastros.clientes.ver"})
	expect(t, comum.do("GET", "/v1/grupos-acesso", nil), 403)
	expect(t, admin.do("GET", "/v1/grupos-acesso", nil), 200)
	req, err := http.NewRequestWithContext(t.Context(), "GET", h2.srv.URL+"/metrics", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer coleta-teste")
	coleta, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer coleta.Body.Close()
	b, err := io.ReadAll(coleta.Body)
	if err != nil || coleta.StatusCode != 200 {
		t.Fatalf("coleta: %v %d", err, coleta.StatusCode)
	}
	texto := string(b)
	for _, quer := range []string{`efeito="negar"`, `efeito="permitir"`, "nitrous_aprovacoes_abertas{", "nitrous_acesso_decisoes_total{", "nitrous_acesso_decisao_segundos_bucket{", "nitrous_acesso_compilar_segundos_count", "nitrous_acesso_cache_total{resultado=\"acerto\"}",
		"nitrous_acesso_log_fila ", "nitrous_acesso_log_descartes_total ", "nitrous_emergencia_ativa "} {
		if !strings.Contains(texto, quer) {
			t.Errorf("falta %q nas métricas", quer)
		}
	}
	for _, proibido := range []string{tenant.String(), email, "usuario_id", "tenant_id"} {
		if strings.Contains(texto, proibido) {
			t.Errorf("a métrica vazou %q", proibido)
		}
	}
}
