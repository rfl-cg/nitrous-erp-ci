package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
)

// Revisão CF-09 (Claude Opus 5.5): reproduções dos achados.

type ipRev struct {
	h     *harness
	admin *client
	loja  string
}

func novoIPRev(t *testing.T, nome string) ipRev {
	h := setupCfg(t, func(c *config.Config) { c.TrustedProxies = "127.0.0.1/32" })
	admin, _ := h.empresa(nome)
	loja := admin.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	return ipRev{h, admin, loja}
}

func (r ipRev) req(t *testing.T, method, path, token, ip string, body any) resp {
	t.Helper()
	b, _ := json.Marshal(body)
	cab := map[string]string{"X-Forwarded-For": ip}
	if token != "" {
		cab["Authorization"] = "Bearer " + token
	}
	s := ""
	if body != nil {
		s = string(b)
	}
	return requisicaoJSON(t, r.h, method, path, s, cab)
}

func (r ipRev) login(t *testing.T, email, senha, ip string) resp {
	t.Helper()
	return r.req(t, "POST", "/v1/auth/login?modo=token", "", ip, map[string]any{"email": email, "senha": senha})
}

// O teste original (TestLimiteIPFuncionario) manda o GET inteiro de volta no PUT; aqui o corpo é limpo
// e o 422 precisa vir do campo ips.
func TestRevCF09AdminNaoSeTranca(t *testing.T) {
	r := novoIPRev(t, "Rev IP Admin")
	me := r.admin.do("GET", "/v1/auth/me", nil).M()
	fid := me["funcionario_id"].(string)
	f := r.admin.do("GET", "/v1/funcionarios/"+fid, nil).M()
	in := map[string]any{"nome": f["nome"], "email": f["email"], "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": f["acesso"].(map[string]any)["grupo_id"]}, "ips": []string{"198.51.100.1"}}
	// corpo no formato do teste original (GET inteiro de volta)
	f["ips"] = []string{"198.51.100.1"}
	t.Logf("PUT com o GET inteiro: %s", r.admin.do("PUT", "/v1/funcionarios/"+fid, f).Body)
	x := r.admin.do("PUT", "/v1/funcionarios/"+fid, in)
	expect(t, x, 422)
	if !strings.Contains(string(x.Body), "ips") {
		t.Fatalf("422 não veio do campo ips: %s", x.Body)
	}
	in["ips"] = []string{"127.0.0.0/8"}
	expect(t, r.admin.do("PUT", "/v1/funcionarios/"+fid, in), 200)
	expect(t, r.admin.do("GET", "/v1/auth/me", nil), 200)
}

// Proxy que concatena: só o último IP não confiável vale; IPv4 mapeado em IPv6 casa com a regra IPv4.
func TestRevCF09CadeiaXFF(t *testing.T) {
	r := novoIPRev(t, "Rev IP XFF")
	in := map[string]any{"nome": "Cadeia", "email": "cadeia@nitrous.test", "ips": []string{"192.0.2.0/24"}, "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupoVendedor(t, r.admin), "senha": "senha-forte-123"}}
	expect(t, r.admin.do("POST", "/v1/funcionarios", in), 201)
	expect(t, r.login(t, "cadeia@nitrous.test", "senha-forte-123", "192.0.2.9, 198.51.100.1"), 403)
	expect(t, r.login(t, "cadeia@nitrous.test", "senha-forte-123", "198.51.100.1, 192.0.2.9"), 200)
	expect(t, r.login(t, "cadeia@nitrous.test", "senha-forte-123", "::ffff:192.0.2.9"), 200)
	expect(t, r.login(t, "cadeia@nitrous.test", "senha-forte-123", "lixo"), 403) // cai no IP do proxy
}

func grupoVendedor(t *testing.T, c *client) string {
	t.Helper()
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			return g["id"].(string)
		}
	}
	t.Fatal("sem grupo Vendedor")
	return ""
}

// ACHADO: quem tem cadastros.funcionarios.editar e está restrito por IP apaga a própria lista
// (de dentro da rede permitida) e passa a entrar de qualquer IP.
func TestRevCF09RestritoNaoLiberaAPropriaLista(t *testing.T) {
	r := novoIPRev(t, "Rev IP Gerente")
	g := r.admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Gerente RH", "permissoes": []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.editar"}})
	expect(t, g, 201)
	in := map[string]any{"nome": "Gerente", "email": "gerente.ip@nitrous.test", "ips": []string{"192.0.2.0/24"}, "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}
	c := r.admin.do("POST", "/v1/funcionarios", in)
	expect(t, c, 201)
	id := c.M()["id"].(string)
	expect(t, r.login(t, "gerente.ip@nitrous.test", "senha-forte-123", "198.51.100.1"), 403)

	l := r.login(t, "gerente.ip@nitrous.test", "senha-forte-123", "192.0.2.4")
	expect(t, l, 200)
	tok := l.M()["access_token"].(string)
	delete(in["acesso"].(map[string]any), "senha")
	in["ips"] = []string{}
	x := r.req(t, "PUT", "/v1/funcionarios/"+id, tok, "192.0.2.4", in)
	t.Logf("PUT da própria lista: %d %s", x.Status, x.Body)
	if x.Status == 200 {
		depois := r.login(t, "gerente.ip@nitrous.test", "senha-forte-123", "198.51.100.1")
		t.Fatalf("funcionário restrito removeu a própria lista de IPs (PUT 200); login de fora agora: %d", depois.Status)
	}
}

// COMPORTAMENTO DOCUMENTADO (PENDENCIAS.md, decisão do Rafael): de fora da lista, a senha certa responde 403 e a
// errada 401, o que confirma a senha a quem está fora — igual ao horário de acesso. O teste fixa esse comportamento.
func TestRevCF09ForaDaListaNaoConfirmaSenha(t *testing.T) {
	r := novoIPRev(t, "Rev IP Oraculo")
	in := map[string]any{"nome": "Oraculo", "email": "oraculo@nitrous.test", "ips": []string{"192.0.2.0/24"}, "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupoVendedor(t, r.admin), "senha": "senha-forte-123"}}
	expect(t, r.admin.do("POST", "/v1/funcionarios", in), 201)
	errada := r.login(t, "oraculo@nitrous.test", "senha-errada-123", "198.51.100.1")
	certa := r.login(t, "oraculo@nitrous.test", "senha-forte-123", "198.51.100.1")
	if errada.Status != 401 || certa.Status != 403 {
		t.Fatalf("de fora da lista: senha errada %d (esperado 401), senha certa %d (esperado 403) (%s)", errada.Status, certa.Status, certa.Body)
	}
}

// ACHADO (regra 11): a tela de funcionário espalha o GET no corpo do PUT e só tira os campos que conhecia
// (Funcionarios.tsx, salvar); o novo ip_atual só de saída volta no corpo e o Huma recusa (422 unexpected property).
// Editar qualquer funcionário existente pela tela quebra; o mesmo vale para integrações que fazem GET→PUT.
func TestRevCF09EdicaoComoAWeb(t *testing.T) {
	r := novoIPRev(t, "Rev IP Web")
	in := map[string]any{"nome": "Editavel", "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": false}}
	c := r.admin.do("POST", "/v1/funcionarios", in)
	expect(t, c, 201)
	id := c.M()["id"].(string)
	body := r.admin.do("GET", "/v1/funcionarios/"+id, nil).M()
	for _, k := range []string{"id", "codigo", "codigo_gerente_definido", "foto_id", "criado_em", "atualizado_em"} {
		delete(body, k)
	}
	ac := body["acesso"].(map[string]any)
	body["acesso"] = map[string]any{"permitir": ac["permitir"]}
	body["telefone"] = "7133334444"
	expect(t, r.admin.do("PUT", "/v1/funcionarios/"+id, body), 200)
}

func TestRevCF09IntegracaoCF05(t *testing.T) {
	r := novoIPRev(t, "IP CF05")
	g := r.admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Editor IP", "permissoes": []string{"cadastros.funcionarios.editar", "cadastros.funcionarios.ver"}})
	expect(t, g, 201)
	criar := func(email string) (string, map[string]any, string) {
		in := map[string]any{"nome": email, "email": email, "ips": []string{"192.0.2.0/24"}, "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}
		f := r.admin.do("POST", "/v1/funcionarios", in)
		expect(t, f, 201)
		l := r.login(t, email, "senha-forte-123", "192.0.2.4")
		expect(t, l, 200)
		delete(in["acesso"].(map[string]any), "senha")
		return f.M()["id"].(string), in, l.M()["access_token"].(string)
	}
	id, a, token := criar("colega.a@nitrous.test")
	_, _, b := criar("colega.b@nitrous.test")
	a["ips"] = []string{}
	expect(t, r.req(t, "PUT", "/v1/funcionarios/"+id, b, "192.0.2.4", a), 403)
	a["ips"] = []string{"198.51.100.0/24"}
	expect(t, r.admin.do("PUT", "/v1/funcionarios/"+id, a), 200)
	negado := r.req(t, "GET", "/v1/auth/me", token, "192.0.2.4", nil)
	expect(t, negado, 403)
	if !strings.Contains(string(negado.Body), "seu IP") {
		t.Fatal(string(negado.Body))
	}
	a["ips"] = []string{"192.0.2.0/24"}
	expect(t, r.admin.do("PUT", "/v1/funcionarios/"+id, a), 200)
	expect(t, r.req(t, "GET", "/v1/auth/me", token, "192.0.2.4", nil), 200)
	// Remover a loja diretamente reproduz a revogacao sem emitir outro JWT.
	_, err := r.h.db.Sys.Exec(context.Background(), "DELETE FROM user_lojas WHERE user_id=(SELECT user_id FROM funcionarios WHERE id=$1)", id)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, r.req(t, "GET", "/v1/auth/me", token, "192.0.2.4", nil), 401)
}

// No MCP, o IP barrado vira 403 (com a mensagem do IP, sem WWW-Authenticate): um 401 faria o cliente OAuth reautorizar.
func TestRevCF09MCPForaDaListaResponde403(t *testing.T) {
	r := novoIPRev(t, "Rev IP MCP")
	in := map[string]any{"nome": "Agente IP", "email": "mcp.ip@nitrous.test", "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupoVendedor(t, r.admin), "senha": "senha-forte-123"}}
	c := r.admin.do("POST", "/v1/funcionarios", in)
	expect(t, c, 201)
	l := r.login(t, "mcp.ip@nitrous.test", "senha-forte-123", "192.0.2.4")
	expect(t, l, 200)
	p, err := r.h.app.IAM.Verify(context.Background(), l.M()["access_token"].(string))
	if err != nil {
		t.Fatal(err)
	}
	p.Perms = []string{"*"}
	chave, err := r.h.app.IAM.CriarChave(authctx.With(context.Background(), p), iam.ChaveInput{Nome: "MCP IP", Escopos: []string{"mcp:read"}})
	if err != nil {
		t.Fatal(err)
	}
	in["ips"] = []string{"192.0.2.0/24"}
	delete(in["acesso"].(map[string]any), "senha")
	expect(t, r.admin.do("PUT", "/v1/funcionarios/"+c.M()["id"].(string), in), 200)
	cab := func(ip, token string) map[string]string {
		return map[string]string{"X-Forwarded-For": ip, "Authorization": "Bearer " + token, "Accept": "application/json, text/event-stream"}
	}
	corpo := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	fora := requisicaoJSON(t, r.h, "POST", "/mcp", corpo, cab("198.51.100.1", chave.Chave))
	if fora.Status != 403 || !strings.Contains(string(fora.Body), "IP") {
		t.Fatalf("MCP de fora da lista: %d %s", fora.Status, fora.Body)
	}
	if dentro := requisicaoJSON(t, r.h, "POST", "/mcp", corpo, cab("192.0.2.4", chave.Chave)); dentro.Status == 401 || dentro.Status == 403 {
		t.Fatalf("MCP de dentro da lista barrado: %d %s", dentro.Status, dentro.Body)
	}
	// Token inexistente continua 401.
	if x := requisicaoJSON(t, r.h, "POST", "/mcp", corpo, cab("192.0.2.4", "token-inexistente")); x.Status != 401 {
		t.Fatalf("token inválido: %d %s", x.Status, x.Body)
	}
}

// Só o administrador (permissão "*") muda o horário de acesso, mesmo de funcionário sem usuário.
func TestRevCF09HorarioSemUsuarioSoAdministrador(t *testing.T) {
	r := novoIPRev(t, "Rev Horario")
	g := r.admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Gerente RH 2", "permissoes": []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.editar"}})
	expect(t, g, 201)
	expect(t, r.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente", "email": "gerente.hor@nitrous.test", "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	c := r.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Sem usuário", "lojas": []string{r.loja}, "acesso": map[string]any{"permitir": false}})
	expect(t, c, 201)
	id := c.M()["id"].(string)
	in := c.M()
	for _, k := range []string{"id", "codigo", "codigo_gerente_definido", "foto_id", "criado_em", "atualizado_em", "ip_atual"} {
		delete(in, k)
	}
	in["horario"] = map[string]any{"entrada": "08:00", "inicio_almoco": "12:00", "fim_almoco": "13:00", "saida": "18:00", "dias": []int{1, 2, 3, 4, 5}}
	gerente := login(t, r.h, "gerente.hor@nitrous.test", "senha-forte-123")
	if x := gerente.do("PUT", "/v1/funcionarios/"+id, in); x.Status != 403 {
		t.Fatalf("gerente sem * mudou o horário de funcionário sem usuário: %d %s", x.Status, x.Body)
	}
	expect(t, r.admin.do("PUT", "/v1/funcionarios/"+id, in), 200)
}
