package app_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"nitrous/api/internal/platform/config"
)

// MEL-02: tela «Melhorias» do console do dono (issues do GitHub). Só o dono; o token nunca sai do servidor.

type ghMelhorias struct {
	mu        sync.Mutex
	criadas   []map[string]any
	listagens int
	token     string
}

func novoGH(t *testing.T) (*httptest.Server, *ghMelhorias) {
	g := &ghMelhorias{}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/rfl-cg/nitrous-erp/issues", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.token = r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			g.criadas = append(g.criadas, b)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"number": 77}`)
			return
		}
		g.listagens++
		_, _ = io.WriteString(w, `[
		 {"number":5,"title":"Erro ao salvar pedido","body":"falha no POST","state":"open","html_url":"https://github.com/x/5","comments":1,"created_at":"2026-11-30T10:00:00Z","updated_at":"2026-11-30T10:00:00Z","user":{"login":"bot"},"labels":[{"name":"sentry"}]},
		 {"number":4,"title":"PR que não conta","state":"open","pull_request":{"url":"x"},"created_at":"2026-11-29T10:00:00Z","updated_at":"2026-11-29T10:00:00Z","labels":[]},
		 {"number":3,"title":"Relatório por loja","body":"ideia boa","state":"open","html_url":"https://github.com/x/3","comments":0,"created_at":"2026-11-28T10:00:00Z","updated_at":"2026-11-28T10:00:00Z","user":{"login":"rfl-cg"},"labels":[{"name":"ideia"},{"name":"em-construcao"}]},
		 {"number":2,"title":"Atalho no pedido","body":"","state":"closed","html_url":"https://github.com/x/2","comments":0,"created_at":"2026-11-27T10:00:00Z","updated_at":"2026-11-27T10:00:00Z","user":{"login":"rfl-cg"},"labels":[{"name":"ideia"},{"name":"em-producao"}]},
		 {"number":1,"title":"Descartada","body":null,"state":"closed","html_url":"https://github.com/x/1","comments":0,"created_at":"2026-11-26T10:00:00Z","updated_at":"2026-11-26T10:00:00Z","user":{"login":"rfl-cg"},"labels":[{"name":"bug"}]}]`)
	})
	mux.HandleFunc("/repos/rfl-cg/nitrous-erp/issues/5", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"number":5,"title":"Erro ao salvar pedido","body":"falha no POST","state":"open","html_url":"https://github.com/x/5","comments":1,"created_at":"2026-11-30T10:00:00Z","updated_at":"2026-11-30T10:00:00Z","user":{"login":"bot"},"labels":[{"name":"sentry"}]}`)
	})
	mux.HandleFunc("/repos/rfl-cg/nitrous-erp/issues/5/comments", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"body":"Já vi isto.","created_at":"2026-11-30T11:00:00Z","user":{"login":"rfl-cg"}}]`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, g
}

func setupMelhorias(t *testing.T, comToken bool) (*harness, *ghMelhorias) {
	srv, g := novoGH(t)
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.GitHubIssuesRepo = "rfl-cg/nitrous-erp"
		c.GitHubAPIURL = srv.URL
		c.Console.Host = "" // dev: o console vale em qualquer host
		if comToken {
			c.GitHubIssuesToken = "ghp_tokenSECRETO12345"
		}
	})
	return h, g
}

func TestMelhoriasConsoleSoDono(t *testing.T) {
	h, g := setupMelhorias(t, true)
	outro, _ := h.empresa("Empresa Comum Melhorias")
	rotas := [][2]string{{"GET", "/v1/plataforma/melhorias"}, {"GET", "/v1/plataforma/melhorias/5"}, {"POST", "/v1/plataforma/melhorias"},
		{"GET", "/v1/plataforma/melhorias/anexos/00000000-0000-0000-0000-000000000000.png"}}
	for _, r := range rotas {
		expect(t, h.anon().do(r[0], r[1], nil), 401)
		var corpo any
		if r[0] == "POST" {
			corpo = map[string]any{"tipo": "ideia", "titulo": "Quero algo"}
		}
		res := outro.do(r[0], r[1], corpo)
		expect(t, res, 404)
		if strings.Contains(string(res.Body), "melhoria") {
			t.Fatalf("o 404 não pode revelar o console: %s", res.Body)
		}
	}
	// dono sem a verificação em duas etapas: o console recusa
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	r := dono.do("GET", "/v1/plataforma/melhorias", nil)
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "duas-etapas-necessaria") {
		t.Fatal(string(r.Body))
	}
	if g.listagens != 0 || len(g.criadas) != 0 {
		t.Fatal("quem não é dono não pode fazer o servidor falar com o GitHub")
	}
}

func TestMelhoriasConsoleListaDetalheECache(t *testing.T) {
	h, g := setupMelhorias(t, true)
	dono := donoComDuasEtapas(t, h)

	r := dono.do("GET", "/v1/plataforma/melhorias", nil)
	expect(t, r, 200)
	var l struct {
		Configurado bool `json:"configurado"`
		Total       int  `json:"total"`
		Itens       []struct {
			Numero int    `json:"numero"`
			Tipo   string `json:"tipo"`
			Status string `json:"status"`
		} `json:"itens"`
		Contagem map[string]int `json:"contagem"`
	}
	r.JSON(&l)
	if !l.Configurado || l.Total != 4 {
		t.Fatalf("a PR não conta e restam 4: %s", r.Body)
	}
	quero := map[int][2]string{5: {"sentry", "nova"}, 3: {"ideia", "em_construcao"}, 2: {"ideia", "em_producao"}, 1: {"bug", "fechada"}}
	for _, i := range l.Itens {
		if q := quero[i.Numero]; q[0] != i.Tipo || q[1] != i.Status {
			t.Fatalf("#%d: tipo %s status %s, queria %v", i.Numero, i.Tipo, i.Status, q)
		}
	}
	if l.Itens[0].Numero != 5 || l.Contagem["nova"] != 1 || l.Contagem["fechada"] != 1 {
		t.Fatalf("ordem ou contagem: %s", r.Body)
	}
	// filtros e busca
	r = dono.do("GET", "/v1/plataforma/melhorias?tipo=ideia&status=em_producao", nil)
	r.JSON(&l)
	if l.Total != 1 || l.Itens[0].Numero != 2 {
		t.Fatalf("filtro: %s", r.Body)
	}
	r = dono.do("GET", "/v1/plataforma/melhorias?q=relat%C3%B3rio", nil)
	r.JSON(&l)
	if l.Total != 1 || l.Itens[0].Numero != 3 {
		t.Fatalf("busca: %s", r.Body)
	}
	// o GitHub foi consultado uma vez só (cache de 60 s), e o token nunca aparece na resposta
	if g.listagens != 1 || g.token != "Bearer ghp_tokenSECRETO12345" {
		t.Fatalf("listagens %d token %q", g.listagens, g.token)
	}
	if strings.Contains(string(r.Body), "SECRETO") {
		t.Fatal("token na resposta")
	}

	r = dono.do("GET", "/v1/plataforma/melhorias/5", nil)
	expect(t, r, 200)
	m := r.M()
	coms, _ := m["lista_comentarios"].([]any)
	if m["corpo"] != "falha no POST" || len(coms) != 1 {
		t.Fatalf("detalhe: %s", r.Body)
	}
	expect(t, dono.do("GET", "/v1/plataforma/melhorias/999", nil), 404)
}

func TestMelhoriasConsoleCriaComImagemESanitiza(t *testing.T) {
	h, g := setupMelhorias(t, true)
	dono := donoComDuasEtapas(t, h)
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

	r := dono.do("POST", "/v1/plataforma/melhorias", map[string]any{"tipo": "bug", "titulo": "Erro com joao@cliente.com.br", "descricao": "Falou com @fulano sobre #12, CPF 123.456.789-09",
		"imagem_base64": base64.StdEncoding.EncodeToString(png)})
	expect(t, r, 201)
	m := r.M()
	imagem, _ := m["imagem"].(string)
	if m["numero"].(float64) != 77 || !strings.HasSuffix(imagem, ".png") {
		t.Fatal(string(r.Body))
	}
	if len(g.criadas) != 1 {
		t.Fatal("não chegou ao GitHub")
	}
	c := g.criadas[0]
	titulo, corpo := c["title"].(string), c["body"].(string)
	for _, proibido := range []string{"joao@cliente", "123.456.789-09", "@fulano", "#12"} {
		if strings.Contains(titulo+corpo, proibido) {
			t.Fatalf("%q vazou para o GitHub: %s %s", proibido, titulo, corpo)
		}
	}
	if !strings.Contains(corpo, "/#melhorias?anexo="+imagem) || strings.Contains(corpo, "SECRETO") {
		t.Fatalf("link do print: %s", corpo)
	}
	if et, _ := c["labels"].([]any); len(et) != 1 || et[0] != "bug" {
		t.Fatalf("etiquetas: %v", c["labels"])
	}
	// o print abre pelo console, com login, e só ele
	img := dono.do("GET", "/v1/plataforma/melhorias/anexos/"+imagem, nil)
	expect(t, img, 200)
	if img.Header.Get("Content-Type") != "image/png" || len(img.Body) != len(png) {
		t.Fatalf("imagem: %s %d", img.Header.Get("Content-Type"), len(img.Body))
	}
	expect(t, dono.do("GET", "/v1/plataforma/melhorias/anexos/..%2f..%2fetc.png", nil), 404)

	// arquivo que não é imagem e tipo inválido
	r = dono.do("POST", "/v1/plataforma/melhorias", map[string]any{"tipo": "ideia", "titulo": "Com anexo ruim", "imagem_base64": base64.StdEncoding.EncodeToString([]byte("#!/bin/sh\nrm -rf /"))})
	expect(t, r, 422)
	r = dono.do("POST", "/v1/plataforma/melhorias", map[string]any{"tipo": "sentry", "titulo": "Tipo errado"})
	expect(t, r, 422)
	if len(g.criadas) != 1 {
		t.Fatal("entrada inválida não pode virar issue")
	}
}

func TestMelhoriasConsoleSemTokenConfiguracaoPendente(t *testing.T) {
	h, g := setupMelhorias(t, false)
	dono := donoComDuasEtapas(t, h)
	r := dono.do("GET", "/v1/plataforma/melhorias", nil)
	expect(t, r, 200)
	if r.M()["configurado"] != false || len(r.M()["itens"].([]any)) != 0 {
		t.Fatal(string(r.Body))
	}
	r = dono.do("POST", "/v1/plataforma/melhorias", map[string]any{"tipo": "ideia", "titulo": "Sem token"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "configuracao-pendente") || !strings.Contains(string(r.Body), "Configuração pendente") {
		t.Fatal(string(r.Body))
	}
	if g.listagens != 0 || len(g.criadas) != 0 {
		t.Fatal("sem token não há chamada ao GitHub")
	}
}
