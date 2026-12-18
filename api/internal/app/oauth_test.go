package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/rede"
)

func oauthEmpresa(h *harness, nome string) (*client, string) {
	email := fmt.Sprintf("oauth%d@nitrous.test", seq.Add(1))
	r := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": nome, "nome": "Admin OAuth", "email": email, "senha": "senha-forte-123"})
	expect(h.t, r, 200)
	return &client{h: h, token: r.M()["access_token"].(string)}, email
}
func oauthForm(c *client, path string, v url.Values) resp {
	req, _ := http.NewRequest("POST", c.h.srv.URL+path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.send(req)
}
func oauthPedido(t *testing.T, c *client) map[string]any {
	t.Helper()
	r := c.do("POST", "/oauth/register", map[string]any{"client_name": "Agente de teste", "redirect_uris": []string{"http://127.0.0.1:4321/cb"}})
	expect(t, r, 201)
	verifier := strings.Repeat("a", 43)
	h := sha256.Sum256([]byte(verifier))
	return map[string]any{"client_id": r.M()["client_id"], "redirect_uri": "http://127.0.0.1:4321/cb", "response_type": "code", "code_challenge": base64.RawURLEncoding.EncodeToString(h[:]), "code_challenge_method": "S256", "state": "estado + / intacto", "scope": "mcp:read mcp:write", "resource": "http://localhost:8080/mcp"}
}
func oauthCode(t *testing.T, c *client, p map[string]any) string {
	t.Helper()
	m := c.do("GET", "/v1/auth/me", nil).M()
	loja := m["loja_atual"].(map[string]any)["id"]
	r := c.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": loja, "permitir": true})
	expect(t, r, 200)
	u, e := url.Parse(r.M()["url"].(string))
	if e != nil {
		t.Fatal(e)
	}
	if u.Query().Get("state") != p["state"] {
		t.Fatal("state alterado")
	}
	return u.Query().Get("code")
}
func oauthExchange(p map[string]any, code string) url.Values {
	return url.Values{"grant_type": {"authorization_code"}, "client_id": {p["client_id"].(string)}, "resource": {p["resource"].(string)}, "redirect_uri": {p["redirect_uri"].(string)}, "code_verifier": {strings.Repeat("a", 43)}, "code": {code}}
}
func oauthAccess(t *testing.T, c *client, p map[string]any) map[string]any {
	t.Helper()
	r := oauthForm(c, "/oauth/token", oauthExchange(p, oauthCode(t, c, p)))
	expect(t, r, 200)
	return r.M()
}

func TestOAuthDescobertaRegistro(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth")
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server"} {
		expect(t, c.do("GET", path, nil), 200)
	}
	r := (&client{h: h}).do("POST", "/mcp", nil)
	expect(t, r, 401)
	if !strings.Contains(r.Header.Get("WWW-Authenticate"), `resource_metadata="http://localhost:8080/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("challenge: %s", r.Header)
	}
	for _, u := range []string{"http://example.com/cb", "javascript:alert(1)", "https://example.com/cb#x", "https://user:pass@example.com/cb"} {
		expect(t, c.do("POST", "/oauth/register", map[string]any{"client_name": "Inválido", "redirect_uris": []string{u}}), 400)
	}
	p := oauthPedido(t, c)
	for _, field := range []string{"code_challenge_method", "scope", "resource", "redirect_uri", "client_id"} {
		old := p[field]
		p[field] = "invalido"
		expect(t, c.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": "00000000-0000-0000-0000-000000000000", "permitir": true}), 422)
		p[field] = old
	}
	q := url.Values{}
	for k, v := range p {
		q.Set(k, v.(string))
	}
	req, _ := http.NewRequest("GET", h.srv.URL+"/oauth/authorize?"+q.Encode(), nil)
	hc := &http.Client{CheckRedirect: rede.SemRedirecionar}
	res, e := hc.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 302 || !strings.HasPrefix(res.Header.Get("Location"), "http://localhost:5173/oauth/autorizar?") {
		t.Fatal(res.StatusCode, res.Header)
	}
	r = c.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": "00000000-0000-0000-0000-000000000000", "permitir": false})
	expect(t, r, 200)
	if !strings.Contains(r.M()["url"].(string), "error=access_denied") {
		t.Fatal(r.M())
	}
}
func TestOAuthCodigoPKCE(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth códigos")
	p := oauthPedido(t, c)
	code := oauthCode(t, c, p)
	v := oauthExchange(p, code)
	for _, field := range []string{"code_verifier", "resource", "redirect_uri", "client_id"} {
		old := v.Get(field)
		v.Set(field, "incorreto")
		expect(t, oauthForm(c, "/oauth/token", v), 400)
		v.Set(field, old)
	}
	r := oauthForm(c, "/oauth/token", v)
	expect(t, r, 200)
	access := r.M()["access_token"].(string)
	s, e := mcpSession(t, h, access)
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
	expect(t, oauthForm(c, "/oauth/token", v), 400)
	if s, e := mcpSession(t, h, access); e == nil {
		s.Close()
		t.Fatal("replay do código não revogou tokens")
	}
	code = oauthCode(t, c, p)
	now := h.app.IAM.Now
	h.app.IAM.Now = func() time.Time { return now().Add(61 * time.Second) }
	expect(t, oauthForm(c, "/oauth/token", oauthExchange(p, code)), 400)
	h.app.IAM.Now = now
}
func TestOAuthRefreshRevogacao(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth refresh")
	p := oauthPedido(t, c)
	tk := oauthAccess(t, c, p)
	v := url.Values{"grant_type": {"refresh_token"}, "client_id": {p["client_id"].(string)}, "resource": {p["resource"].(string)}, "refresh_token": {tk["refresh_token"].(string)}}
	v.Set("scope", "inexistente")
	bad := oauthForm(c, "/oauth/token", v)
	expect(t, bad, 400)
	if bad.M()["error"] != "invalid_scope" {
		t.Fatal(bad.M())
	}
	v.Del("scope")
	r := oauthForm(c, "/oauth/token", v)
	expect(t, r, 200)
	newAccess := r.M()["access_token"].(string)
	if r.M()["refresh_token"] == tk["refresh_token"] {
		t.Fatal("refresh não girou")
	}
	expect(t, oauthForm(c, "/oauth/token", v), 400)
	if s, e := mcpSession(t, h, newAccess); e == nil {
		s.Close()
		t.Fatal("replay não revogou família")
	}
	tk = oauthAccess(t, c, p)
	expect(t, oauthForm(c, "/oauth/revoke", url.Values{"client_id": {p["client_id"].(string)}, "token": {tk["refresh_token"].(string)}}), 200)
	if s, e := mcpSession(t, h, tk["access_token"].(string)); e == nil {
		s.Close()
		t.Fatal("token revogado aceito")
	}
	tk = oauthAccess(t, c, p)
	r = c.do("GET", "/v1/oauth/conexoes", nil)
	expect(t, r, 200)
	var conexoes []map[string]any
	r.JSON(&struct {
		Items *[]map[string]any `json:"items"`
	}{&conexoes})
	if len(conexoes) != 1 {
		t.Fatal(conexoes)
	}
	expect(t, c.do("DELETE", "/v1/oauth/conexoes/"+conexoes[0]["id"].(string), nil), 204)
	if s, e := mcpSession(t, h, tk["access_token"].(string)); e == nil {
		s.Close()
		t.Fatal("conexão revogada aceitou token")
	}
	// Autorizar e revogar ficam na auditoria, com o usuário como ator.
	var acoes []string
	if e := h.db.Sys.QueryRow(context.Background(), `SELECT array_agg(acao ORDER BY created_at, id) FROM audit_log WHERE entidade='oauth_conexao' AND entidade_id=$1 AND ator_tipo='usuario'`, conexoes[0]["id"]).Scan(&acoes); e != nil {
		t.Fatal(e)
	}
	if strings.Join(acoes, ",") != "autorizada,revogada" {
		t.Fatalf("auditoria: %v", acoes)
	}
}
func TestIsolamentoOAuthPermissoes(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth A")
	b, _ := oauthEmpresa(h, "OAuth B")
	p := oauthPedido(t, c)
	lojaB := b.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	expect(t, c.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": lojaB, "permitir": true}), 403)
	expect(t, b.do("POST", "/v1/clientes", clientePJ("11222333000181", "Somente B")), 201)
	tk := oauthAccess(t, c, p)
	token := tk["access_token"].(string)
	ctx := context.Background()
	s, e := mcpSession(t, h, token)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	tools, e := s.ListTools(ctx, &mcp.ListToolsParams{})
	if e != nil || len(tools.Tools) == 0 {
		t.Fatal(e)
	}
	res, e := s.CallTool(ctx, &mcp.CallToolParams{Name: "buscar_clientes", Arguments: map[string]any{}})
	if e != nil || !strings.Contains(textoMCP(res), `"total":0`) {
		t.Fatal(e, res)
	}
	r := b.do("GET", "/v1/oauth/conexoes", nil)
	var conexoes []map[string]any
	r.JSON(&struct {
		Items *[]map[string]any `json:"items"`
	}{&conexoes})
	if len(conexoes) != 0 {
		t.Fatal("conexões vazaram")
	}
	var uid string
	c.do("GET", "/v1/auth/me", nil).JSON(&map[string]any{})
	uid = c.do("GET", "/v1/auth/me", nil).M()["user_id"].(string)
	_, e = h.db.Sys.Exec(ctx, `UPDATE grupos_acesso SET permissoes=ARRAY['cadastros.clientes.ver'] WHERE id=(SELECT grupo_id FROM users WHERE id=$1)`, uid)
	if e != nil {
		t.Fatal(e)
	}
	res, e = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cliente", Arguments: clientePJ("04221987000125", "Sem permissão")})
	if e != nil || !res.IsError {
		t.Fatal("RBAC ignorado", e, res)
	}
	for _, table := range []string{"oauth_concessoes", "oauth_codigos", "oauth_tokens"} {
		var n int
		if e = h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
	_, e = h.db.Sys.Exec(ctx, `UPDATE users SET ativo=false WHERE id=$1`, uid)
	if e != nil {
		t.Fatal(e)
	}
	if s, e := mcpSession(t, h, token); e == nil {
		s.Close()
		t.Fatal("usuário desativado manteve acesso")
	}
}
