package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

// CD-23: quadro dos lotes (arquivo no repositório) e histórico das publicações, com um GitHub falso.

const (
	tokenLotes = "ghp_token_de_leitura_de_teste"
	shaNoAr    = "1111111111111111111111111111111111111111"
	shaAntiga  = "2222222222222222222222222222222222222222"
)

const placarBom = `{"atualizado_em":"2030-03-10T12:00:00-03:00","previsao":"2030-04-01","lotes":[
 {"numero":1,"titulo":"Lote de exemplo publicado","estado":"publicado","pacotes_prontos":3,"pacotes_total":3},
 {"numero":2,"titulo":"Lote de exemplo em teste","estado":"em_teste","pacotes_prontos":2,"pacotes_total":5,"previsao":"2030-03-20","falta":"Testes das telas"}]}`

type ghLotes struct {
	mu      sync.Mutex
	placar  string
	status  int // 0 = 200
	commits int
	auth    []string
}

func (g *ghLotes) mudar(f func()) { g.mu.Lock(); defer g.mu.Unlock(); f() }

func (g *ghLotes) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.auth = append(g.auth, r.Header.Get("Authorization"))
	switch {
	case strings.HasPrefix(r.URL.Path, "/repos/exemplo/repo/contents/"):
		if g.status != 0 {
			if g.status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "120")
			}
			w.WriteHeader(g.status)
			return
		}
		if r.URL.Path != "/repos/exemplo/repo/contents/docs/placar.json" || r.URL.Query().Get("ref") != "placar" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "file", "encoding": "base64", "size": len(g.placar), "content": base64.StdEncoding.EncodeToString([]byte(g.placar))})
	case r.URL.Path == "/repos/exemplo/repo/commits/"+shaNoAr && r.URL.Query().Get("per_page") == "1":
		g.commits++
		_ = json.NewEncoder(w).Encode(map[string]any{"html_url": "https://github.com/exemplo/repo/commit/" + shaNoAr,
			"commit": map[string]any{"message": "Corrige a soma do carrinho\n\nDetalhe que não aparece"}})
	default:
		g.commits++
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
}

type placarResposta struct {
	Configurado bool     `json:"configurado"`
	Disponivel  bool     `json:"disponivel"`
	Falta       []string `json:"falta"`
	Problema    string   `json:"problema"`
	LidoEm      *string  `json:"lido_em"`
	TentarApos  *string  `json:"tentar_apos"`
	Placar      *struct {
		Lotes []struct {
			Numero int    `json:"numero"`
			Estado string `json:"estado"`
		} `json:"lotes"`
	} `json:"placar"`
}

type publicacoesResposta struct {
	Total int `json:"total"`
	Itens []struct {
		Versao    string `json:"versao"`
		Titulo    string `json:"titulo"`
		Link      string `json:"link"`
		Migration string `json:"migration"`
		NoAr      bool   `json:"no_ar"`
	} `json:"itens"`
}

func setupLotes(t *testing.T, mod func(*config.Config)) *harness {
	t.Helper()
	t.Setenv("NITROUS_SENTRY_RELEASE", shaNoAr)
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		if mod != nil {
			mod(c)
		}
	})
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas, plataforma_publicacoes`); err != nil {
		t.Fatal(err)
	}
	return h
}

func comGitHubLotes(g *ghLotes, t *testing.T) func(*config.Config) {
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	return func(c *config.Config) {
		c.Console.GitHubReadToken, c.Console.GitHubRepo, c.Console.GitHubAPIURL = tokenLotes, "exemplo/repo", srv.URL
		c.Console.GitHubPlacar = "placar:docs/placar.json"
	}
}

func TestPublicacaoRegistradaUmaVezPorVersaoESemGitHub(t *testing.T) {
	h := setupLotes(t, nil)
	ctx := context.Background()
	for range 2 {
		if err := h.app.Plataforma.RegistrarPublicacao(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_publicacoes (versao, primeira_subida) VALUES ($1, '2100-01-01')`, shaAntiga); err != nil {
		t.Fatal(err)
	}
	outro, _ := h.empresa("Empresa Comum")
	dono := donoComDuasEtapas(t, h)
	for _, rota := range []string{"/v1/plataforma/lotes", "/v1/plataforma/publicacoes"} {
		expect(t, outro.do("GET", rota, nil), 404)
	}
	var p publicacoesResposta
	dono.do("GET", "/v1/plataforma/publicacoes", nil).JSON(&p)
	// a data fixa e distante da antiga (2100) a deixa na frente; a registrada agora é a do servidor no ar
	if p.Total != 2 || len(p.Itens) != 2 || p.Itens[0].Versao != shaAntiga || p.Itens[0].NoAr || p.Itens[1].Versao != shaNoAr || !p.Itens[1].NoAr || p.Itens[1].Titulo != "" || p.Itens[1].Migration == "" {
		t.Fatalf("publicações: %+v", p)
	}
	var segunda publicacoesResposta
	dono.do("GET", "/v1/plataforma/publicacoes?pagina=2&por_pagina=1", nil).JSON(&segunda)
	if segunda.Total != 2 || len(segunda.Itens) != 1 || segunda.Itens[0].Versao != shaNoAr {
		t.Fatalf("página 2: %+v", segunda)
	}
	var q placarResposta
	dono.do("GET", "/v1/plataforma/lotes", nil).JSON(&q)
	if q.Configurado || q.Placar != nil || strings.Join(q.Falta, ",") != "NITROUS_GITHUB_READ_TOKEN,NITROUS_GITHUB_PLACAR" {
		t.Fatalf("sem configuração: %+v", q)
	}
}

func TestPublicacaoTituloDoGitHub(t *testing.T) {
	g := &ghLotes{placar: placarBom}
	h := setupLotes(t, comGitHubLotes(g, t))
	ctx := context.Background()
	if err := h.app.Plataforma.RegistrarPublicacao(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_publicacoes (versao, primeira_subida) VALUES ($1, '2020-01-01')`, shaAntiga); err != nil {
		t.Fatal(err)
	}
	dono := donoComDuasEtapas(t, h)
	for range 2 {
		r := dono.do("GET", "/v1/plataforma/publicacoes", nil)
		var p publicacoesResposta
		r.JSON(&p)
		if len(p.Itens) != 2 || p.Itens[0].Titulo != "Corrige a soma do carrinho" || p.Itens[0].Link != "https://github.com/exemplo/repo/commit/"+shaNoAr || p.Itens[1].Titulo != "" {
			t.Fatalf("títulos: %+v", p.Itens)
		}
		if strings.Contains(string(r.Body), tokenLotes) {
			t.Fatal("o token apareceu na resposta")
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.commits != 2 {
		t.Fatalf("cada versão é consultada uma vez: %d", g.commits)
	}
	if len(g.auth) == 0 || g.auth[0] != "Bearer "+tokenLotes {
		t.Fatalf("token: %v", g.auth)
	}
}

func TestQuadroDosLotesGuardaOUltimoBom(t *testing.T) {
	g := &ghLotes{placar: placarBom}
	h := setupLotes(t, comGitHubLotes(g, t))
	dono := donoComDuasEtapas(t, h)
	// o relógio do console anda à mão: cada leitura vence o cache sem esperar
	var passou time.Duration
	var mu sync.Mutex
	h.app.Plataforma.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return time.Now().Add(passou) }
	ler := func() (q placarResposta, corpo string) {
		mu.Lock()
		passou += 6 * time.Minute
		mu.Unlock()
		r := dono.do("GET", "/v1/plataforma/lotes", nil)
		expect(t, r, 200)
		r.JSON(&q)
		return q, string(r.Body)
	}
	q, _ := ler()
	if !q.Configurado || !q.Disponivel || q.LidoEm == nil || q.Placar == nil || len(q.Placar.Lotes) != 2 || q.Placar.Lotes[1].Estado != "em_teste" {
		t.Fatalf("leitura boa: %+v", q)
	}
	lido := *q.LidoEm
	for _, caso := range []struct {
		status int
		placar string
		contem string
		apos   bool
	}{
		{status: http.StatusNotFound, contem: "não foi encontrado"},
		{status: http.StatusUnauthorized, contem: "recusou a chave de leitura"},
		{status: http.StatusForbidden, contem: "recusou a chave de leitura"},
		{status: http.StatusInternalServerError, contem: "Não foi possível consultar o GitHub"},
		{placar: `{"atualizado_em":`, contem: "formato esperado"},
		{placar: `{"atualizado_em":"2030-03-10T12:00:00Z","lotes":[{"numero":1,"titulo":"X","estado":"quase","pacotes_prontos":0,"pacotes_total":1}]}`, contem: "estado desconhecido"},
		{placar: `{"atualizado_em":"2030-03-10T12:00:00Z","lotes":[{"numero":1,"titulo":"X","estado":"planejado","pacotes_prontos":2,"pacotes_total":1}]}`, contem: "contagem de pacotes"},
		{placar: `{"atualizado_em":"2030-03-10T12:00:00Z","lotes":[],"outro":1}`, contem: "campos esperados"},
		{placar: `{"atualizado_em":"2030-03-10T12:00:00Z","lotes":[]} {}`, contem: "depois do JSON"},
		{placar: strings.Repeat(" ", 300<<10), contem: "tamanho aceito"},
		{status: http.StatusTooManyRequests, contem: "limitou", apos: true}, // por último: o cliente passa a não chamar
	} {
		g.mudar(func() { g.status, g.placar = caso.status, caso.placar })
		q, corpo := ler()
		if q.Disponivel || !strings.Contains(q.Problema, caso.contem) || q.LidoEm == nil || *q.LidoEm != lido || q.Placar == nil || len(q.Placar.Lotes) != 2 || (q.TentarApos != nil) != caso.apos {
			t.Fatalf("%s/%s: %+v", strconv.Itoa(caso.status), caso.contem, q)
		}
		if strings.Contains(corpo, tokenLotes) {
			t.Fatal("o token apareceu na resposta")
		}
	}
}
