package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/authctx"
)

// S-03: o usuário logado troca a própria senha informando a atual.

type sessaoWeb struct {
	*client
	refresh string
}

// entrar faz login no modo token (o refresh token vem no corpo) e devolve a sessão.
func entrar(t *testing.T, h *harness, email, senha string) sessaoWeb {
	t.Helper()
	r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": senha})
	expect(t, r, 200)
	return sessaoWeb{&client{h: h, token: r.M()["access_token"].(string)}, r.M()["refresh_token"].(string)}
}

func (s sessaoWeb) renovar() resp {
	return s.h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": s.refresh})
}

func (s sessaoWeb) trocar(atual, nova string) resp {
	return s.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": atual, "senha_nova": nova, "refresh_token": s.refresh})
}

func TestMinhaSenhaTrocaERevogaOutrasSessoes(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Minha Senha")
	a := entrar(t, h, email, "senha-forte-123") // sessão que troca a senha
	b := entrar(t, h, email, "senha-forte-123") // outro aparelho

	expect(t, a.trocar("senha-forte-123", "outra-senha-456"), 204)

	// a senha antiga não entra mais; a nova entra
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123"}), 401)
	nova := entrar(t, h, email, "outra-senha-456")
	// as sessões antigas deixam de renovar; a sessão que trocou continua
	expect(t, b.renovar(), 401)
	expect(t, a.renovar(), 200)
	expect(t, nova.renovar(), 200)
	// o access token da própria sessão segue valendo
	expect(t, a.do("GET", "/v1/auth/me", nil), 200)
}

func TestMinhaSenhaSessaoAtualPeloCookie(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Minha Senha Cookie")
	a := entrar(t, h, email, "senha-forte-123")
	b := entrar(t, h, email, "senha-forte-123")
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/auth/minha-senha", strings.NewReader(`{"senha_atual":"senha-forte-123","senha_nova":"outra-senha-456"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.AddCookie(&http.Cookie{Name: "nitrous_refresh", Value: a.refresh})
	expect(t, a.send(req), 204)
	expect(t, a.renovar(), 200)
	expect(t, b.renovar(), 401)
}

func TestMinhaSenhaSemTokenDaSessaoRevogaTodas(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Minha Senha Todas")
	a := entrar(t, h, email, "senha-forte-123")
	expect(t, a.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "outra-senha-456"}), 204)
	expect(t, a.renovar(), 401)
}

func TestMinhaSenhaAtualErradaEPolitica(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Minha Senha Erros")
	a := entrar(t, h, email, "senha-forte-123")

	r := a.trocar("senha-errada-999", "outra-senha-456")
	expect(t, r, 422)
	if strings.Contains(string(r.Body), "senha-errada-999") || !strings.Contains(string(r.Body), "senha_atual") {
		t.Errorf("a resposta deve apontar senha_atual sem devolver o valor: %s", r.Body)
	}
	expect(t, a.renovar(), 200) // nada mudou

	expect(t, a.trocar("senha-forte-123", "curta"), 422)
	r = a.trocar("senha-forte-123", "senha-forte-123")
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "senha_nova") {
		t.Errorf("deveria recusar a nova senha igual à atual: %s", r.Body)
	}
	// nada disso trocou a senha
	entrar(t, h, email, "senha-forte-123")
}

func TestMinhaSenhaLimiteDeTentativas(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Minha Senha Limite")
	a := entrar(t, h, email, "senha-forte-123")
	outro, _ := h.empresa("Minha Senha Outro")

	for i := 0; i < 5; i++ {
		expect(t, a.trocar("errada-"+uuid.NewString(), "outra-senha-456"), 422)
	}
	r := a.trocar("errada-final-1", "outra-senha-456")
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Errorf("429 sem Retry-After")
	}
	// bloqueado: nem a senha certa troca
	expect(t, a.trocar("senha-forte-123", "outra-senha-456"), 429)
	// o limite é por usuário: outro usuário segue trocando
	expect(t, outro.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "outra-senha-456"}), 204)
}

func TestMinhaSenhaAcertoZeraOLimite(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Minha Senha Zera")
	a := entrar(t, h, email, "senha-forte-123")
	for i := 0; i < 4; i++ {
		expect(t, a.trocar("errada-"+uuid.NewString(), "outra-senha-456"), 422)
	}
	expect(t, a.trocar("senha-forte-123", "outra-senha-456"), 204)
	for i := 0; i < 4; i++ {
		expect(t, a.trocar("errada-"+uuid.NewString(), "terceira-senha-789"), 422)
	}
	expect(t, a.trocar("outra-senha-456", "terceira-senha-789"), 204)
}

func TestMinhaSenhaUsuarioDesativado(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Minha Senha Desativado")
	a := entrar(t, h, email, "senha-forte-123")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = false WHERE lower(email) = lower($1)`, email); err != nil {
		t.Fatal(err)
	}
	// o access token ainda é válido por alguns minutos, mas a troca confere o acesso atual
	expect(t, a.trocar("senha-forte-123", "outra-senha-456"), 401)
	var hash string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT senha_hash FROM users WHERE lower(email) = lower($1)`, email).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if ok, _ := iam.ConfereSenha(context.Background(), hash, "senha-forte-123"); !ok {
		t.Errorf("a senha de um usuário desativado não pode mudar")
	}
}

func TestMinhaSenhaChaveAPIEOAuthNaoTrocam(t *testing.T) {
	h := setup(t)
	admin, email := h.empresa("Minha Senha Agentes")
	r := admin.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	chave := r.M()["chave"].(string)

	// pela API HTTP a chave nem autentica
	c := &client{h: h, token: chave}
	expect(t, c.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "outra-senha-456"}), 401)

	// o service recusa qualquer principal que não seja sessão de usuário
	var me map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	uid := uuid.MustParse(me["user_id"].(string))
	for _, tipo := range []string{"chave_api", "oauth"} {
		ctx := authctx.With(context.Background(), authctx.Principal{TenantID: uuid.New(), UserID: uid, Tipo: tipo, Canal: "mcp", Perms: []string{"*"}})
		err := h.app.IAM.TrocarMinhaSenha(ctx, iam.TrocarMinhaSenhaInput{SenhaAtual: "senha-forte-123", SenhaNova: "outra-senha-456"}, "")
		if err == nil || !strings.Contains(err.Error(), "não alteram") {
			t.Errorf("%s deveria ser recusado, veio %v", tipo, err)
		}
	}

	// nenhuma ferramenta MCP troca senha
	s, err := mcpSession(t, h, chave)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tools, err := s.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if strings.Contains(strings.ToLower(tl.Name), "senha") {
			t.Errorf("ferramenta MCP %q mexe com senha", tl.Name)
		}
	}
	// a senha continua a mesma
	entrar(t, h, email, "senha-forte-123")
}

func TestMinhaSenhaSemLoginEAuditoria(t *testing.T) {
	h := setup(t)
	admin, email := h.empresa("Minha Senha Auditoria")
	expect(t, h.anon().do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "outra-senha-456"}), 401)

	a := entrar(t, h, email, "senha-forte-123")
	expect(t, a.trocar("senha-forte-123", "outra-senha-456"), 204)

	// a troca revoga a família das outras sessões na hora (PEN01-F01): o token do cadastro (admin) deixa de valer;
	// quem trocou a senha segue com a própria sessão e lê o histórico por ela
	expect(t, admin.do("GET", "/v1/auth/me", nil), 401)
	var me map[string]any
	eu := a.do("GET", "/v1/auth/me", nil)
	expect(t, eu, 200)
	eu.JSON(&me)
	r := a.do("GET", "/v1/funcionarios/"+me["funcionario_id"].(string)+"/eventos", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "senha_trocada") {
		t.Errorf("a troca deveria aparecer nos eventos do funcionário: %s", r.Body)
	}
	if strings.Contains(string(r.Body), "outra-senha-456") || strings.Contains(string(r.Body), "senha-forte-123") {
		t.Errorf("a auditoria não pode conter senha: %s", r.Body)
	}
}
