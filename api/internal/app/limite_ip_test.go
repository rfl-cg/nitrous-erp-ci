package app_test

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
	"strings"
	"testing"
)

func TestLimiteIPFuncionario(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.TrustedProxies = "127.0.0.1/32" })
	admin, email := h.empresa("IP")
	me := admin.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	var grupos []map[string]any
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	grupo := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			grupo = g["id"].(string)
		}
	}
	in := map[string]any{"nome": "UsuÃ¡rio IP", "email": "ip@nitrous.test", "lojas": []string{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "senha-forte-123"}}
	r := admin.do("POST", "/v1/funcionarios", in)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	login := func(ip string) resp {
		return requisicaoJSON(t, h, "POST", "/v1/auth/login?modo=token", `{"email":"ip@nitrous.test","senha":"senha-forte-123"}`, map[string]string{"X-Forwarded-For": ip})
	}
	r = login("192.0.2.4")
	expect(t, r, 200)
	rt := r.M()["refresh_token"].(string)
	sessao := &client{h: h, token: r.M()["access_token"].(string)}
	expect(t, sessao.do("GET", "/v1/auth/me", nil), 200)
	p, err := h.app.IAM.Verify(context.Background(), sessao.token)
	if err != nil {
		t.Fatal(err)
	}
	p.Perms = []string{"*"}
	chave, err := h.app.IAM.CriarChave(authctx.With(context.Background(), p), iam.ChaveInput{Nome: "IP", Escopos: []string{"mcp:read"}})
	if err != nil {
		t.Fatal(err)
	}
	pedido := oauthPedido(t, sessao)
	tokens := oauthAccess(t, sessao, pedido)
	in["ips"] = []string{"192.0.2.0/24", "2001:db8::/32"}
	in["acesso"].(map[string]any)["senha"] = ""
	expect(t, admin.do("PUT", "/v1/funcionarios/"+id, in), 200)
	if g := admin.do("GET", "/v1/funcionarios/"+id, nil); !strings.Contains(string(g.Body), "2001:db8::/32") {
		t.Fatalf("IPs ausentes: %s", g.Body)
	}
	// SEG-19: os IPs do funcionário saíram do alcance da chave só de leitura (mcp:read); o agente recebe recusa, sem os IPs
	ms := h.sessaoMCP(t, admin)
	result, err := ms.CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_funcionario", Arguments: map[string]any{"id": id}})
	raw, _ := json.Marshal(result)
	if err != nil || !result.IsError || strings.Contains(string(raw), "2001:db8") {
		t.Fatalf("MCP com mcp:read deveria ser recusado (SEG-19): %s %v", raw, err)
	}
	expect(t, login("192.0.2.4"), 200)
	expect(t, login("2001:db8::1"), 200)
	expect(t, login("198.51.100.1"), 403)
	expect(t, sessao.do("GET", "/v1/auth/me", nil), 403)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt}), 403)
	if _, err := h.app.IAM.VerificarChave(context.Background(), chave.Chave); err == nil {
		t.Fatal("chave ignorou IP")
	}
	oauth := iam.NewOAuth(h.app.IAM, "http://localhost:8080", "http://localhost:5173")
	if _, err := oauth.Verificar(context.Background(), tokens["access_token"].(string)); err == nil {
		t.Fatal("OAuth ignorou IP")
	}

	// Outra empresa segue sem restriÃ§Ã£o.
	outro, _ := h.empresa("Outro IP")
	expect(t, outro.do("GET", "/v1/auth/me", nil), 200)
	expect(t, outro.do("GET", "/v1/funcionarios/"+id, nil), 404)
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	admin.do("GET", "/v1/funcionarios", nil).JSON(&lista)
	for _, f := range lista.Items {
		if f["email"] == email {
			r = admin.do("GET", "/v1/funcionarios/"+f["id"].(string), nil)
			self := r.M()
			for _, k := range []string{"id", "codigo", "codigo_gerente_definido", "foto_id", "criado_em", "atualizado_em", "proprio"} {
				delete(self, k)
			}
			self["ips"] = []string{"198.51.100.1"}
			x := admin.do("PUT", "/v1/funcionarios/"+f["id"].(string), self)
			expect(t, x, 422)
			if !strings.Contains(string(x.Body), "ips") {
				t.Fatalf("o 422 deveria ser da regra do IP (campo ips): %s", x.Body)
			}
		}
	}
}

func TestLimiteIPIgnoraCabecalhoForjado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("IP sem proxy")
	me := c.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	in := map[string]any{"nome": "Restrito", "email": "restrito@nitrous.test", "ips": []string{"192.0.2.0/24"}, "lojas": []string{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupos[0]["id"], "senha": "senha-forte-123"}}
	expect(t, c.do("POST", "/v1/funcionarios", in), 201)
	expect(t, requisicaoJSON(t, h, "POST", "/v1/auth/login", `{"email":"restrito@nitrous.test","senha":"senha-forte-123"}`, map[string]string{"X-Forwarded-For": "192.0.2.1", "X-Real-IP": "192.0.2.1"}), 403)
}
