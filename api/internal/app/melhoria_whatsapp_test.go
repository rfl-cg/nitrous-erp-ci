package app_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"nitrous/api/internal/platform/config"
)

// MEL-03: «ideia: …» do dono do produto pelo WhatsApp vira issue no GitHub (aqui, um GitHub falso).

const celDono = "+5571988880010"

type ghServidor struct {
	mu      sync.Mutex
	pedidos []map[string]any
	auth    string
}

func (g *ghServidor) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		g.mu.Lock()
		g.pedidos = append(g.pedidos, m)
		g.auth = r.Header.Get("Authorization")
		n := len(g.pedidos)
		g.mu.Unlock()
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]any{"number": 200 + n})
	})
}

func TestIdeiaDoDonoPeloWhatsApp(t *testing.T) {
	h := setup(t)
	gh := &ghServidor{}
	srvGH := httptest.NewServer(gh.handler())
	t.Cleanup(srvGH.Close)
	l := llmSimples("Resposta do assistente.")
	novoAppAtendente(t, h, l, func(c *config.Config) {
		c.AdminProdutoEmails = []string{emailDono}
		c.GitHubIssuesToken, c.GitHubIssuesRepo, c.GitHubAPIURL = "ghp_token_de_teste_123456", "rfl-cg/nitrous-erp", srvGH.URL
	})
	dono := cadastroComEmail(t, h, "Empresa do Dono Ideia", emailDono)
	celularVerificado(t, h, dono, celDono)
	// o dono NÃO precisa do aceite do Assistente nem da chave da empresa
	r := diz(t, h, celDono, "ideia: Relatório de vendas por hora\ncom @alguem e joao@loja.com.br")
	if !strings.Contains(r, "Ideia registrada: issue #201") || l.chamadas() != 0 {
		t.Fatalf("resposta: %q (%d chamadas da IA)", r, l.chamadas())
	}
	gh.mu.Lock()
	p := gh.pedidos[0]
	auth := gh.auth
	gh.mu.Unlock()
	corpo, _ := p["body"].(string)
	if p["title"] != "Relatório de vendas por hora" || auth != "Bearer ghp_token_de_teste_123456" || strings.Contains(corpo, "joao@loja") || strings.Contains(corpo, " @alguem") {
		t.Fatalf("issue: %v", p)
	}
	if lb, _ := p["labels"].([]any); len(lb) != 1 || lb[0] != "ideia" {
		t.Fatalf("etiquetas: %v", p["labels"])
	}
	// a mesma ideia de novo: sem issue nova
	if r := diz(t, h, celDono, "ideia: Relatório de vendas por hora\ncom @alguem e joao@loja.com.br"); !strings.Contains(r, "#201") || len(gh.pedidos) != 1 {
		t.Fatalf("duplicada: %q", r)
	}
	if r := diz(t, h, celDono, "bug: tela de vendas fecha sozinha"); !strings.Contains(r, "Bug registrado: issue #202") {
		t.Fatalf("bug: %q", r)
	}
	// o dono segue falando normalmente com o Assistente nas outras mensagens: sem aceite, silêncio como antes
	if r := diz(t, h, celDono, "oi"); r != "" {
		t.Fatalf("dono sem aceite do Assistente: %q", r)
	}
}

func TestIdeiaSoParaODono(t *testing.T) {
	h := setup(t)
	gh := &ghServidor{}
	srvGH := httptest.NewServer(gh.handler())
	t.Cleanup(srvGH.Close)
	l := llmSimples("Resposta do assistente.")
	novoAppAtendente(t, h, l, func(c *config.Config) {
		c.AdminProdutoEmails = []string{emailDono}
		c.GitHubIssuesToken, c.GitHubIssuesRepo, c.GitHubAPIURL = "ghp_token_de_teste_123456", "rfl-cg/nitrous-erp", srvGH.URL
	})
	// usuário comum, com tudo liberado para o Assistente: «ideia:» vai ao Assistente, não ao GitHub
	c, _ := h.empresa("Atendente Ideia Comum")
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	if r := diz(t, h, celAt1, "ideia: tirar o fundo da tela"); !strings.Contains(r, "Resposta do assistente") || l.chamadas() != 1 {
		t.Fatalf("não dono: %q (%d chamadas)", r, l.chamadas())
	}
	// número desconhecido: silêncio
	if r := diz(t, h, celAt2, "ideia: x"); r != "" {
		t.Fatalf("desconhecido: %q", r)
	}
	// dono com o celular NÃO confirmado: não vale
	dono := cadastroComEmail(t, h, "Empresa do Dono Sem Confirmar", emailDono)
	expect(t, definirCel(dono, celDono), 200)
	if r := diz(t, h, celDono, "ideia: x"); r != "" {
		t.Fatalf("celular não confirmado: %q", r)
	}
	gh.mu.Lock()
	defer gh.mu.Unlock()
	if len(gh.pedidos) != 0 {
		t.Fatalf("issues criadas indevidamente: %v", gh.pedidos)
	}
}

func TestIdeiaSemTokenConfiguracaoPendente(t *testing.T) {
	h := setup(t)
	novoAppAtendente(t, h, llmSimples("ok"), func(c *config.Config) { c.AdminProdutoEmails = []string{emailDono} })
	dono := cadastroComEmail(t, h, "Empresa do Dono Sem Token", emailDono)
	celularVerificado(t, h, dono, celDono)
	if r := diz(t, h, celDono, "ideia: algo"); !strings.Contains(r, "Configuração pendente") {
		t.Fatalf("sem token: %q", r)
	}
}
