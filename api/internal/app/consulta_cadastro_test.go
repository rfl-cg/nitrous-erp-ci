package app_test

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/config"
)

func TestConsultaCadastroHTTPeMCP(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.FiscalEmissor = "simulado" })
	empresa := func(email string) *client {
		t.Helper()
		r := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{
			"empresa": email, "nome": "Admin", "email": email, "senha": "senha-forte-123",
		})
		expect(t, r, 200)
		return &client{h: h, token: r.M()["access_token"].(string)}
	}
	a := empresa("cadastro-sefaz-a@nitrous.test")
	b := empresa("cadastro-sefaz-b@nitrous.test")
	const path = "/v1/clientes/consulta-cadastro-sefaz"
	expect(t, a.do("POST", path, map[string]any{"uf": "BA", "cnpj": "00000000000000"}), 422)
	expect(t, a.do("POST", path, map[string]any{"uf": "EX", "ie": "123456789"}), 422)
	expect(t, a.do("POST", path, map[string]any{"uf": "RJ", "ie": "123456789"}), 409)

	args := map[string]any{"uf": "BA", "cnpj": "12ABC34501DE35"}
	resposta := a.do("POST", path, args)
	expect(t, resposta, 200)
	var out notas.ConsultaCadastroFiscal
	resposta.JSON(&out)
	if !out.Simulado || len(out.Sugestoes) != 1 || out.Sugestoes[0].IE != "123456789" ||
		out.Sugestoes[0].IndicadorIE == nil || *out.Sugestoes[0].IndicadorIE != 1 {
		t.Fatalf("resposta inesperada: %+v", out)
	}

	agente, _ := novoAgente(t, h, a, "Consulta SEFAZ", "mcp:read")
	if res := agente.chama("consultar_cadastro_sefaz", args); res.IsError || !strings.Contains(textoMCP(res), "123456789") {
		t.Fatalf("consulta MCP: %s", textoMCP(res))
	}

	for i := 0; i < 7; i++ {
		expect(t, a.do("POST", path, args), 200)
	}
	r := a.do("POST", path, args)
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("Retry-After ausente")
	}
	expect(t, b.do("POST", path, args), 200)

	var quantidade int
	var dadosPessoais bool
	err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), bool_or(dados::text LIKE '%12ABC34501DE35%' OR dados::text LIKE '%123456789%')
		FROM audit_log WHERE entidade = 'consulta_cadastro_sefaz'`).Scan(&quantidade, &dadosPessoais)
	if err != nil || quantidade != 11 || dadosPessoais {
		t.Fatalf("auditoria inesperada: %d registros, dados pessoais=%v, erro=%v", quantidade, dadosPessoais, err)
	}
}
