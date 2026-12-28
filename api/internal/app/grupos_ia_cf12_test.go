package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
)

// iaFalsa sobe a API com um provedor OpenAI simulado que responde sempre o texto dado (nunca chama modelo real).
func iaFalsa(t *testing.T, h *harness, texto string, chamadas *int) {
	t.Helper()
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if chamadas != nil {
			*chamadas++
		}
		w.Header().Set("Content-Type", "application/json")
		corpo, _ := json.Marshal(texto)
		w.Write([]byte(`{"model":"gpt-teste","choices":[{"message":{"content":` + string(corpo) + `}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	t.Cleanup(llm.Close)
	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, LimiteIPPorMin: 100000,
		AI: ai.Config{Default: "openai", OpenAIKey: "k", OpenAIBaseURL: llm.URL + "/v1"}}
	srv := httptest.NewServer(app.New(cfg, h.db).Router)
	t.Cleanup(srv.Close)
	h.srv = srv
}

// A sugestão só traz chaves do catálogo (inventadas e curingas caem), vem na ordem do catálogo e não salva nada.
func TestCF12SugestaoFiltradaPeloCatalogo(t *testing.T) {
	h := setup(t)
	iaFalsa(t, h, "```json\n{\"permissoes\":[\"vendas.vendas.ver\",\"cadastros.clientes.ver\",\"inventada.coisa\",\"*\",\"vendas.vendas.ver\"],\"explicacao\":\"Caixa só vende.\"}\n```", nil)
	admin, _ := h.empresa("CF12 filtro")
	var antes []map[string]any
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&antes)

	r := admin.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Caixa da loja: vende e recebe"})
	expect(t, r, 200)
	m := r.M()
	perms := m["permissoes"].([]any)
	if len(perms) != 2 || perms[0] != "cadastros.clientes.ver" || perms[1] != "vendas.vendas.ver" {
		t.Fatalf("permissões: %v", perms)
	}
	if m["descartadas"].(float64) != 2 || m["explicacao"] != "Caixa só vende." || m["provedor"] != "openai" {
		t.Fatalf("resposta: %s", r.Body)
	}
	var depois []map[string]any
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&depois)
	if len(depois) != len(antes) {
		t.Fatal("a sugestão não pode criar grupo")
	}
	// descrição curta demais
	expect(t, admin.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "ab"}), 422)
}

// Quem pede só recebe o que pode conceder; salvar com o que não tem continua barrado (CF-05).
func TestCF12EscaladaContinuaBloqueada(t *testing.T) {
	h := setup(t)
	iaFalsa(t, h, `{"permissoes":["config.grupos","cadastros.clientes.ver","financeiro.pagar.ver"],"explicacao":"x"}`, nil)
	admin, _ := h.empresa("CF12 escalada")
	gerente, _ := usuarioNoGrupo(t, h, admin, "Gerente CF12", []string{"config.grupos", "cadastros.clientes.ver"})
	r := gerente.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Financeiro júnior"})
	expect(t, r, 200)
	m := r.M()
	if p := m["permissoes"].([]any); len(p) != 2 || p[0] != "cadastros.clientes.ver" || p[1] != "config.grupos" {
		t.Fatalf("permissões: %v", p)
	}
	if sp := m["sem_poder"].([]any); len(sp) != 1 || sp[0] != "financeiro.pagar.ver" {
		t.Fatalf("sem_poder: %v", sp)
	}
	// mesmo que alguém envie o que a IA propôs inteiro, o salvamento recusa
	expect(t, gerente.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Escalada", "permissoes": []string{"financeiro.pagar.ver"}}), 403)
	// administração segue imutável
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+grupoID(t, admin, "Administração"), map[string]any{"nome": "Administração", "permissoes": []string{"cadastros.clientes.ver"}}), 409)
	// sem config.grupos não sugere
	sem, _ := usuarioNoGrupo(t, h, admin, "Sem grupos CF12", []string{"cadastros.clientes.ver"})
	expect(t, sem.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Qualquer cargo"}), 403)
}

// Resposta fora do formato vira erro claro (409), nunca 500.
func TestCF12RespostaInvalida(t *testing.T) {
	h := setup(t)
	iaFalsa(t, h, "Não sei responder isso.", nil)
	admin, _ := h.empresa("CF12 formato")
	r := admin.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Estoquista"})
	expect(t, r, 409)
}

// Sem provedor de IA configurado: mensagem clara (409), sem 500; o catálogo de provedores mostra que nenhum está ativo.
func TestCF12SemProvedorDeIA(t *testing.T) {
	h := setup(t) // setup não configura chave de IA
	admin, _ := h.empresa("CF12 sem IA")
	r := admin.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Estoquista"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "provedor de IA") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	var prov []map[string]any
	admin.do("GET", "/v1/ia/provedores", nil).JSON(&prov)
	for _, p := range prov {
		if p["configurado"] == true {
			t.Fatalf("provedor configurado sem chave: %v", p)
		}
	}
}

// iaComStatus sobe a API com um provedor simulado que responde o status e o corpo dados (erro do provedor, por exemplo).
func iaComStatus(t *testing.T, h *harness, status int, corpo string) {
	t.Helper()
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(corpo))
	}))
	t.Cleanup(llm.Close)
	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, LimiteIPPorMin: 100000,
		AI: ai.Config{Default: "openai", OpenAIKey: "k", OpenAIBaseURL: llm.URL + "/v1"}}
	srv := httptest.NewServer(app.New(cfg, h.db).Router)
	t.Cleanup(srv.Close)
	h.srv = srv
}

// Erro 5xx do provedor: a resposta é a mensagem genérica (409), sem o texto do provedor nem o status; o detalhe vai só para o log.
func TestCF12ErroDoProvedorNaoVazaDetalhe(t *testing.T) {
	h := setup(t)
	iaComStatus(t, h, http.StatusInternalServerError, `{"error":"detalhe interno do provedor ZZ-9921"}`)
	admin, _ := h.empresa("CF12 erro provedor")
	r := admin.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Estoquista da loja"})
	expect(t, r, 409)
	if m := r.M(); m["detail"] != "Não foi possível obter a sugestão do assistente. Tente novamente mais tarde." {
		t.Fatalf("mensagem: %s", r.Body)
	}
	for _, vazou := range []string{"ZZ-9921", "500", "provedor de IA"} {
		if strings.Contains(string(r.Body), vazou) {
			t.Fatalf("a resposta vazou %q: %s", vazou, r.Body)
		}
	}
}

// Dez sugestões por minuto por pessoa; a 11ª recebe 429 com Retry-After e não chega ao provedor.
func TestCF12LimiteDeSugestoesPorPessoa(t *testing.T) {
	h := setup(t)
	chamadas := 0
	iaFalsa(t, h, `{"permissoes":["vendas.vendas.ver"],"explicacao":"ok"}`, &chamadas)
	admin, _ := h.empresa("CF12 limite")
	outro, _ := usuarioNoGrupo(t, h, admin, "Outro CF12 limite", []string{"config.grupos"})
	for i := 0; i < 10; i++ {
		expect(t, admin.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Caixa da loja"}), 200)
	}
	r := admin.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Caixa da loja"})
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatalf("sem Retry-After: %v", r.Header)
	}
	if m := r.M(); m["detail"] != "Muitas sugestões em pouco tempo. Tente novamente em instantes." {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if chamadas != 10 {
		t.Fatalf("o provedor foi chamado %d vezes, esperava 10", chamadas)
	}
	// o limite é por pessoa: outro usuário com a mesma permissão segue sugerindo
	expect(t, outro.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Caixa da loja"}), 200)
}

// A ferramenta MCP passa pelo mesmo service: a chave de API sem config.grupos (o escopo mcp:write não a inclui) recebe
// a mesma recusa da HTTP, e nada é sugerido nem salvo. O caminho feliz fica para quando o escopo decidir incluí-lo.
func TestCF12MCPSugerirPermissoesMesmaRegra(t *testing.T) {
	h := setup(t)
	iaFalsa(t, h, `{"permissoes":["vendas.vendas.ver"],"explicacao":"Só vende."}`, nil)
	c, _ := h.empresa("CF12 MCP")
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "sugerir_permissoes_grupo", Arguments: map[string]any{"descricao": "Caixa da loja"}})
	if err != nil {
		t.Fatal(err)
	}
	texto := textoMCP(res)
	if !res.IsError || !strings.Contains(texto, "Você não tem permissão") {
		t.Fatalf("sugerir_permissoes_grupo sem config.grupos: %s", texto)
	}
}

// A auditoria registra o pedido sem a descrição do cargo (texto livre pode trazer dado pessoal).
func TestCF12AuditoriaSemDescricao(t *testing.T) {
	h := setup(t)
	iaFalsa(t, h, `{"permissoes":["vendas.vendas.ver"],"explicacao":"ok"}`, nil)
	admin, _ := h.empresa("CF12 auditoria")
	expect(t, admin.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Caixa SEGREDO-AUD-4471 da loja"}), 200)
	ctx := context.Background()
	var n, sem int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE acao='sugestao_permissoes'`).Scan(&n)
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE acao='sugestao_permissoes' AND dados::text LIKE '%SEGREDO-AUD-4471%'`).Scan(&sem)
	if n == 0 || sem != 0 {
		t.Fatalf("auditoria: %d linhas, %d com a descrição", n, sem)
	}
}
