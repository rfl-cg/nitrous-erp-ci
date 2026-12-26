package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/config"
)

// S-01: bloqueantes da revisão de segurança (complementa seguranca_revisao_test.go).

func requisicaoJSON(t *testing.T, h *harness, method, path, body string, cab map[string]string) resp {
	t.Helper()
	req, _ := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range cab {
		req.Header.Set(k, v)
	}
	return h.anon().send(req)
}

func tentaLogin(h *harness, email, senha string) resp {
	return h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": senha})
}

// O bloqueio por e-mail vale também para a senha certa, devolve Retry-After, não atinge outro e-mail,
// e o acerto antes do limite zera o contador.
func TestAuthLoginBloqueioPorEmail(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteLoginEmail = 3 })
	_, email := h.empresa("Seg Bloqueio")
	_, outro := h.empresa("Seg Outro")

	// acertar zera: 2 erros + acerto + 2 erros ainda não bloqueia
	for i := 0; i < 2; i++ {
		expect(t, tentaLogin(h, email, "errada-123"), 401)
	}
	expect(t, tentaLogin(h, email, "senha-forte-123"), 200)
	for i := 0; i < 2; i++ {
		expect(t, tentaLogin(h, email, "errada-123"), 401)
	}

	expect(t, tentaLogin(h, email, "errada-123"), 401) // 3ª falha seguida
	r := tentaLogin(h, email, "senha-forte-123")       // a senha certa durante o bloqueio
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" || !strings.Contains(r.Header.Get("Content-Type"), "problem+json") {
		t.Errorf("429 sem Retry-After ou fora do RFC 9457: %v %s", r.Header, r.Body)
	}
	if strings.Contains(string(r.Body), "senha-forte-123") {
		t.Error("o 429 não pode ecoar a senha")
	}
	// e-mail em outra caixa também cai no mesmo contador
	expect(t, tentaLogin(h, strings.ToUpper(email), "senha-forte-123"), 429)
	// outro e-mail segue normal
	expect(t, tentaLogin(h, outro, "senha-forte-123"), 200)
	// e-mail que não existe também é limitado (o limite não revela quais cadastros existem)
	for i := 0; i < 3; i++ {
		expect(t, tentaLogin(h, "ninguem@nitrous.test", "qualquer-123"), 401)
	}
	expect(t, tentaLogin(h, "ninguem@nitrous.test", "qualquer-123"), 429)
}

// Por IP: login, cadastro, /oauth/token e /publico/* têm contador próprio; o cabeçalho X-Forwarded-For só vale
// quando o proxy está na lista de confiáveis.
func TestAuthLimitePorIP(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteIPPorMin = 4 })
	for i := 0; i < 4; i++ {
		r := requisicaoJSON(t, h, "POST", "/v1/auth/login", fmt.Sprintf(`{"email":"x%d@nitrous.test","senha":"qualquer-123"}`, i), map[string]string{"X-Forwarded-For": fmt.Sprintf("198.51.100.%d", i)})
		expect(t, r, 401)
	}
	r := requisicaoJSON(t, h, "POST", "/v1/auth/login", `{"email":"y@nitrous.test","senha":"qualquer-123"}`, map[string]string{"X-Forwarded-For": "198.51.100.99"})
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" || !strings.Contains(r.Header.Get("Content-Type"), "problem+json") {
		t.Errorf("429 sem Retry-After ou fora do RFC 9457: %v", r.Header)
	}
	// os outros grupos têm contador próprio
	expect(t, requisicaoJSON(t, h, "POST", "/v1/auth/cadastro", `{}`, nil), 422)
	for i := 0; i < 4; i++ {
		requisicaoJSON(t, h, "GET", "/v1/publico/pedidos/token-que-nao-existe", "", nil)
	}
	expect(t, requisicaoJSON(t, h, "GET", "/v1/publico/pedidos/token-que-nao-existe", "", nil), 429)
	for i := 0; i < 4; i++ {
		requisicaoJSON(t, h, "POST", "/oauth/token", `{}`, nil)
	}
	expect(t, requisicaoJSON(t, h, "POST", "/oauth/token", `{}`, nil), 429)
	for i := 0; i < 4; i++ {
		requisicaoJSON(t, h, "POST", "/oauth/register", `{}`, nil)
	}
	expect(t, requisicaoJSON(t, h, "POST", "/oauth/register", `{}`, nil), 429)

	// atrás de proxy confiável, o IP é o do cabeçalho: clientes diferentes não dividem o contador
	h2 := setupCfg(t, func(c *config.Config) { c.LimiteIPPorMin = 2; c.TrustedProxies = "127.0.0.0/8" })
	for _, ip := range []string{"198.51.100.1", "198.51.100.2", "198.51.100.3"} {
		for i := 0; i < 2; i++ {
			expect(t, requisicaoJSON(t, h2, "POST", "/v1/auth/login", `{"email":"z@nitrous.test","senha":"qualquer-123"}`, map[string]string{"X-Forwarded-For": ip}), 401)
		}
	}
	expect(t, requisicaoJSON(t, h2, "POST", "/v1/auth/login", `{"email":"z@nitrous.test","senha":"qualquer-123"}`, map[string]string{"X-Forwarded-For": "198.51.100.1"}), 429)
}

// Rotas autenticadas não entram no limite por IP.
func TestAuthLimitePorIPNaoAtingeRotasAutenticadas(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteIPPorMin = 3 })
	admin, _ := h.empresa("Seg IP Livre")
	for i := 0; i < 10; i++ {
		expect(t, admin.do("GET", "/v1/auth/me", nil), 200)
	}
}

// A validação 422 do Huma não pode devolver a senha (nem outro segredo) que veio no corpo.
func TestErro422NaoEcoaSegredos(t *testing.T) {
	h := setup(t)
	for _, c := range []struct{ path, body string }{
		{"/v1/auth/login", `{"senha":"minha-senha-secreta-1"}`},
		{"/v1/auth/login", `{"email":"nao-e-email","senha":"minha-senha-secreta-1"}`},
		{"/v1/auth/cadastro", `{"empresa":"X","nome":"Y","senha":"minha-senha-secreta-1"}`},
		{"/v1/auth/cadastro", `{"empresa":"X","nome":"Y","email":"x@nitrous.test","senha":"minha-senha-secreta-1","cnpj":123}`},
	} {
		r := requisicaoJSON(t, h, "POST", c.path, c.body, nil)
		expect(t, r, 422)
		if strings.Contains(string(r.Body), "minha-senha-secreta-1") {
			t.Errorf("%s %s: o 422 ecoou a senha: %s", c.path, c.body, r.Body)
		}
	}
	// erro de campo comum continua útil
	r := requisicaoJSON(t, h, "POST", "/v1/auth/login", `{"email":"nao-e-email","senha":"x"}`, nil)
	if !strings.Contains(string(r.Body), "email") {
		t.Errorf("o 422 deveria apontar o campo email: %s", r.Body)
	}
}

// O cookie apagado no logout sai com os mesmos atributos do cookie criado.
func TestAuthLogoutApagaCookieComOsMesmosAtributos(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.CookieSecure = true })
	_, email := h.empresa("Seg Cookie")
	r := tentaLogin(h, email, "senha-forte-123")
	expect(t, r, 200)
	criado := r.Header.Get("Set-Cookie")
	r = requisicaoJSON(t, h, "POST", "/v1/auth/logout", `{}`, map[string]string{"Cookie": criado})
	expect(t, r, 204)
	apagado := r.Header.Get("Set-Cookie")
	for _, attr := range []string{"Secure", "HttpOnly", "SameSite=Lax", "Path=/v1/auth"} {
		if !strings.Contains(criado, attr) || !strings.Contains(apagado, attr) {
			t.Errorf("atributo %s: criado=%q apagado=%q", attr, criado, apagado)
		}
	}
	if !strings.Contains(apagado, "Max-Age=0") && !strings.Contains(apagado, "Expires=") {
		t.Errorf("o cookie do logout deveria expirar: %q", apagado)
	}
}

// A chave de API vale o que o criador vale hoje: perder permissão tira da chave; perder o acesso derruba a chave.
func TestPermChaveAPIAcompanhaOCriador(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Chave Vida")
	perm := []string{"config.chaves_api", "cadastros.clientes.criar", "cadastros.clientes.ver"}
	ti, _ := usuarioNoGrupo(t, h, admin, "Operador", perm)
	r := ti.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	chave := r.M()["chave"].(string)

	chamar := func(nome string, args map[string]any) bool {
		s, err := mcpSession(t, h, chave)
		if err != nil {
			t.Fatalf("sessão: %v", err)
		}
		defer s.Close()
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		return err == nil && !res.IsError
	}
	if !chamar("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Autorizado"}) {
		t.Fatal("o criador pode criar clientes; a chave também deveria")
	}
	if chamar("buscar_fornecedores", map[string]any{}) {
		t.Error("o criador não vê fornecedores; a chave não pode ver")
	}

	// o grupo perde "criar clientes": a chave perde junto, sem recriar
	gid := grupoID(t, admin, "Operador")
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+gid, map[string]any{"nome": "Operador", "permissoes": []string{"config.chaves_api", "cadastros.clientes.ver"}}), 200)
	if chamar("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Depois"}) {
		t.Error("a chave manteve a permissão que o criador perdeu")
	}

	// criador excluído: a chave é recusada
	var me map[string]any
	ti.do("GET", "/v1/auth/me", nil).JSON(&me)
	expect(t, admin.do("DELETE", "/v1/funcionarios/"+me["funcionario_id"].(string), nil), 204)
	if s, err := mcpSession(t, h, chave); err == nil {
		s.Close()
		t.Error("a chave de um criador excluído deveria ser recusada (401)")
	}
}

// Ninguém dá permissão que não tem: grupos e funcionários.
func TestPermNinguemDaPermissaoQueNaoTem(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Concede")
	adm := grupoID(t, admin, "Administração")
	gestor, loja := usuarioNoGrupo(t, h, admin, "Gestor", []string{"config.grupos", "cadastros.funcionarios.ver", "cadastros.funcionarios.criar", "cadastros.funcionarios.editar", "cadastros.clientes.ver"})

	// grupos: não cria grupo com permissão que não tem, nem com "*"
	expect(t, gestor.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Poderoso", "permissoes": []string{"*"}}), 403)
	expect(t, gestor.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Financeiro X", "permissoes": []string{"financeiro.pagar.ver"}}), 403)
	r := gestor.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Consulta", "permissoes": []string{"cadastros.clientes.ver"}})
	expect(t, r, 201)
	consulta := r.M()["id"].(string)
	// nem altera grupo que tem permissão que ele não tem
	vend := grupoID(t, admin, "Vendedor")
	expect(t, gestor.do("PUT", "/v1/grupos-acesso/"+vend, map[string]any{"nome": "Vendedor", "permissoes": []string{}}), 403)

	horario := map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}}
	novo := func(c *client, email, grupo string) resp {
		return c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Fulano", "email": email, "lojas": []string{loja}, "horario": horario,
			"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "senha-nova-123"}})
	}
	expect(t, novo(gestor, "f1@nitrous.test", adm), 403)
	expect(t, novo(gestor, "f2@nitrous.test", vend), 403)
	expect(t, novo(gestor, "f3@nitrous.test", consulta), 201)

	// quem não tem config.grupos não define grupo, mesmo com permissão de funcionários
	rh, _ := usuarioNoGrupo(t, h, admin, "RH2", []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.criar", "cadastros.funcionarios.editar"})
	expect(t, novo(rh, "b@nitrous.test", consulta), 403)
	// funcionário sem acesso ao sistema continua podendo ser criado pelo RH
	r = rh.do("POST", "/v1/funcionarios", map[string]any{"nome": "Sem acesso", "lojas": []string{loja}, "horario": horario, "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)

	// o RH edita a ficha do administrador sem mexer no acesso dele, mas não troca o e-mail nem a senha
	var me map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	var ficha map[string]any
	rh.do("GET", "/v1/funcionarios/"+me["funcionario_id"].(string), nil).JSON(&ficha)
	for _, k := range []string{"id", "codigo", "criado_em", "atualizado_em", "codigo_gerente_definido"} {
		delete(ficha, k)
	}
	ficha["telefone"] = "7133334444"
	if ac, ok := ficha["acesso"].(map[string]any); ok {
		delete(ac, "senha")
	}
	expect(t, rh.do("PUT", "/v1/funcionarios/"+me["funcionario_id"].(string), ficha), 200)
	ficha["email"] = "tomado@nitrous.test"
	expect(t, rh.do("PUT", "/v1/funcionarios/"+me["funcionario_id"].(string), ficha), 403)
}

// SEG-08 M3: o bloqueio curto é por e-mail E IP; quem espalha o spam por um IP só não trava o dono do e-mail, e só as
// senhas erradas contam para o teto do e-mail inteiro (4x o limite). O acerto zera.
func TestAuthLoginBloqueioNaoTravaODonoDeFora(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteLoginEmail = 3; c.TrustedProxies = "127.0.0.0/8" })
	_, email := h.empresa("Seg Trava Fora")
	tenta := func(ip, senha string) resp {
		return requisicaoJSON(t, h, "POST", "/v1/auth/login", fmt.Sprintf(`{"email":%q,"senha":%q}`, email, senha), map[string]string{"X-Forwarded-For": ip})
	}
	// o atacante gasta o limite do IP dele
	for i := 0; i < 3; i++ {
		expect(t, tenta("198.51.100.10", "errada-123"), 401)
	}
	expect(t, tenta("198.51.100.10", "errada-123"), 429)
	// o dono, de outro IP, entra normalmente
	expect(t, tenta("203.0.113.5", "senha-forte-123"), 200)

	// falhas de vários IPs somam no teto do e-mail inteiro (3 x 4 = 12)...
	for i := 0; i < 12; i++ {
		expect(t, tenta(fmt.Sprintf("198.51.100.%d", 20+i/3), "errada-123"), 401)
	}
	expect(t, tenta("203.0.113.77", "senha-forte-123"), 429)
}

// O acerto zera o teto do e-mail: 11 falhas espalhadas + acerto + novas falhas não bloqueiam.
func TestAuthLoginAcertoZeraOTetoDoEmail(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteLoginEmail = 3; c.TrustedProxies = "127.0.0.0/8" })
	_, email := h.empresa("Seg Teto Zera")
	tenta := func(ip, senha string) resp {
		return requisicaoJSON(t, h, "POST", "/v1/auth/login", fmt.Sprintf(`{"email":%q,"senha":%q}`, email, senha), map[string]string{"X-Forwarded-For": ip})
	}
	for i := 0; i < 11; i++ {
		expect(t, tenta(fmt.Sprintf("198.51.100.%d", 40+i/3), "errada-123"), 401)
	}
	expect(t, tenta("203.0.113.9", "senha-forte-123"), 200)
	for i := 0; i < 11; i++ {
		expect(t, tenta(fmt.Sprintf("198.51.100.%d", 60+i/3), "errada-123"), 401)
	}
}
