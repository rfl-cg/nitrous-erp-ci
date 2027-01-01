package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/config"
)

// CD-47: issues do GitHub no console do dono. GitHub e Sentry são servidores falsos; nada sai para a rede.

const tokenIssues = "ghp_tokenSECRETO12345"

type ghIssues struct {
	mu      sync.Mutex
	issues  []map[string]any // a mais nova primeiro, como o GitHub devolve
	proximo int
	posts   int
	fora    bool          // a leitura e a criação respondem 500
	perde   int           // as próximas N criações gravam a issue e respondem 500 (a resposta se perdeu)
	demora  time.Duration // atraso na criação, para sobrepor duas chamadas
	// recusaPost é o status que a criação devolve (0 = cria); tentativas conta os POST que chegaram
	recusaPost int
	tentativas int
}

func (g *ghIssues) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/repos/exemplo/repo/issues" || r.Header.Get("Authorization") != "Bearer "+tokenIssues {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	g.mu.Lock()
	demora := g.demora
	g.mu.Unlock()
	if r.Method == http.MethodPost && demora > 0 {
		time.Sleep(demora) // espera:ok segura a criação para as chamadas simultâneas se sobreporem
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fora {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if r.Method != http.MethodPost {
		_ = json.NewEncoder(w).Encode(g.issues)
		return
	}
	g.tentativas++
	if g.recusaPost != 0 {
		if g.recusaPost == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "600")
		}
		w.WriteHeader(g.recusaPost)
		return
	}
	var in struct {
		Title  string   `json:"title"`
		Body   string   `json:"body"`
		Labels []string `json:"labels"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	g.posts++
	g.proximo++
	labels := []map[string]string{}
	for _, l := range in.Labels {
		labels = append(labels, map[string]string{"name": l})
	}
	agora := time.Now().UTC().Format(time.RFC3339)
	g.issues = append([]map[string]any{{"number": g.proximo, "title": in.Title, "body": in.Body, "state": "open", "labels": labels,
		"created_at": agora, "updated_at": agora, "html_url": fmt.Sprintf("https://github.com/exemplo/repo/issues/%d", g.proximo)}}, g.issues...)
	if g.perde > 0 {
		g.perde--
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_, _ = io.WriteString(w, fmt.Sprintf(`{"number": %d}`, g.proximo))
}

func (g *ghIssues) mudar(fn func()) { g.mu.Lock(); defer g.mu.Unlock(); fn() }

func (g *ghIssues) quantas() (posts int, textos string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	b, _ := json.Marshal(g.issues)
	return g.posts, string(b)
}

func issueFalsa(n int, titulo, estado, motivoEstado, criada, fechada string, etiquetas ...string) map[string]any {
	labels := []map[string]string{}
	for _, l := range etiquetas {
		labels = append(labels, map[string]string{"name": l})
	}
	m := map[string]any{"number": n, "title": titulo, "body": "", "state": estado, "labels": labels, "created_at": criada, "updated_at": criada,
		"html_url": fmt.Sprintf("https://github.com/exemplo/repo/issues/%d", n)}
	if motivoEstado != "" {
		m["state_reason"] = motivoEstado
	}
	if fechada != "" {
		m["closed_at"] = fechada
	}
	return m
}

type cenarioIssues struct {
	h    *harness
	gh   *ghIssues
	dono *client
}

// setupIssues sobe a API com o GitHub falso; extra acrescenta configuração (ex.: o Sentry falso).
func setupIssues(t *testing.T, comToken bool, extra func(*config.Config)) cenarioIssues {
	t.Helper()
	g := &ghIssues{proximo: 100, issues: []map[string]any{}}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.Host = ""
		c.GitHubIssuesRepo = "exemplo/repo"
		c.GitHubAPIURL = srv.URL
		if comToken {
			c.GitHubIssuesToken = tokenIssues
		}
		if extra != nil {
			extra(c)
		}
	})
	limpar := func() {
		execSys(t, h, `TRUNCATE plataforma_issues_vinculos, plataforma_auditoria, plataforma_sessoes`)
		execSys(t, h, `DELETE FROM plataforma_config WHERE chave = 'issues_sentry_desde'`)
	}
	limpar()
	t.Cleanup(limpar) // plataforma_config e os vínculos não têm tenant: valem para os outros testes
	return cenarioIssues{h: h, gh: g, dono: donoComDuasEtapas(t, h)}
}

func (c cenarioIssues) lista(t *testing.T, query string) map[string]any {
	t.Helper()
	r := c.dono.do("GET", "/v1/plataforma/issues"+query, nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "SECRETO") {
		t.Fatalf("o token não pode sair do servidor: %s", r.Body)
	}
	return r.M()
}

func numeros(pagina map[string]any) string {
	var n []string
	for _, i := range pagina["itens"].([]any) {
		n = append(n, fmt.Sprint(i.(map[string]any)["numero"]))
	}
	return strings.Join(n, ",")
}

func novaIssueCorpo(pedido uuid.UUID, titulo, descricao string) map[string]any {
	return map[string]any{"pedido": pedido.String(), "tipo": "erro", "prioridade": "alta", "titulo": titulo, "descricao": descricao,
		"motivo": "erro relatado em atendimento"}
}

func TestPlataformaIssuesSoDono(t *testing.T) {
	c := setupIssues(t, true, nil)
	outro, _ := c.h.empresa("Empresa Comum Issues")
	for _, r := range []struct {
		metodo, rota string
		corpo        any
	}{
		{"GET", "/v1/plataforma/issues", nil},
		{"POST", "/v1/plataforma/issues", novaIssueCorpo(uuid.New(), "Falha ao salvar", "")},
		{"PUT", "/v1/plataforma/issues/regras", map[string]any{"sentry_abre_issue": true, "motivo": "ligar a regra automática"}},
	} {
		expect(t, c.h.anon().do(r.metodo, r.rota, r.corpo), 401)
		expect(t, outro.do(r.metodo, r.rota, r.corpo), 404)
	}
	if posts, _ := c.gh.quantas(); posts != 0 {
		t.Fatalf("quem não é o dono abriu issue: %d", posts)
	}
}

func TestPlataformaIssuesSemToken(t *testing.T) {
	c := setupIssues(t, false, nil)
	p := c.lista(t, "")
	if p["configurado"] != false || len(p["itens"].([]any)) != 0 {
		t.Fatalf("sem token: %v", p)
	}
	r := c.dono.do("POST", "/v1/plataforma/issues", novaIssueCorpo(uuid.New(), "Falha ao salvar", ""))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "NITROUS_GITHUB_ISSUES_TOKEN") {
		t.Fatalf("a recusa nomeia a variável: %s", r.Body)
	}
}

func TestPlataformaIssuesListaFiltrosENumeros(t *testing.T) {
	c := setupIssues(t, true, nil)
	agora := time.Now().UTC()
	ha := func(d time.Duration) string { return agora.Add(-d).Format(time.RFC3339) }
	const dia = 24 * time.Hour
	c.gh.mudar(func() {
		c.gh.issues = []map[string]any{
			issueFalsa(6, "Atualizar dependência", "open", "", ha(time.Hour), "", "dependencies", "prioridade:baixa"),
			issueFalsa(5, "Falha no pedido", "open", "", ha(2*time.Hour), "", "bug", "sentry", "prioridade:alta"),
			issueFalsa(4, "Relatório por loja", "open", "", ha(3*dia), "", "enhancement", "ideia", "lote:67"),
			issueFalsa(3, "Volta da falha", "open", "reopened", ha(4*dia), "", "bug", "revisao", "prioridade:media"),
			issueFalsa(2, "Corrigida", "closed", "completed", ha(3*dia), ha(dia), "bug"),
			{"number": 9, "title": "PR que não conta", "state": "open", "pull_request": map[string]any{"url": "x"}, "created_at": ha(dia), "updated_at": ha(dia)},
		}
	})
	p := c.lista(t, "")
	if p["configurado"] != true || p["disponivel"] != true || p["truncada"] != false || numeros(p) != "5,3,6,4" {
		t.Fatalf("abertas por prioridade: %v %s", p, numeros(p))
	}
	r := p["resumo"].(map[string]any)
	for chave, quer := range map[string]float64{"abertas": 4, "abertas_prioridade_alta": 1, "abertas_do_sentry": 1, "fechadas_7_dias": 1, "reabertas": 1} {
		if r[chave] != quer {
			t.Fatalf("resumo %s = %v, quer %v (%v)", chave, r[chave], quer, r)
		}
	}
	if h := r["horas_para_fechar"].(float64); h < 47 || h > 49 {
		t.Fatalf("tempo médio para fechar: %v", h)
	}
	abertas, fechadas := 0.0, 0.0
	serie := p["serie"].([]any)
	for _, d := range serie {
		abertas += d.(map[string]any)["abertas"].(float64)
		fechadas += d.(map[string]any)["fechadas"].(float64)
	}
	if len(serie) != 14 || abertas != 5 || fechadas != 1 {
		t.Fatalf("série: %d dias, %v abertas, %v fechadas", len(serie), abertas, fechadas)
	}
	porNumero := map[string]map[string]any{}
	for _, i := range p["itens"].([]any) {
		m := i.(map[string]any)
		porNumero[fmt.Sprint(m["numero"])] = m
	}
	for n, quer := range map[string][3]string{"6": {"atualizacao", "verificacao", "baixa"}, "5": {"erro", "sentry", "alta"}, "4": {"funcao", "ideia", ""}, "3": {"erro", "revisao", "media"}} {
		i := porNumero[n]
		if i["tipo"] != quer[0] || i["origem"] != quer[1] || fmt.Sprint(i["prioridade"]) != quer[2] {
			t.Fatalf("classificação da %s: %v", n, i)
		}
	}
	for query, quer := range map[string]string{
		"?tipo=erro":                "5,3",
		"?origem=ideia":             "4",
		"?prioridade=sem":           "4",
		"?situacao=fechada":         "2",
		"?situacao=todas&tipo=erro": "5,3,2",
		"?q=relat":                  "4",
		"?q=%235":                   "5",
		"?ordem=recentes":           "6,5,4,3",
		"?por_pagina=3&pagina=2":    "4",
		"?por_pagina=3&pagina=9":    "",
	} {
		if got := numeros(c.lista(t, query)); got != quer {
			t.Fatalf("%s: %q, quer %q", query, got, quer)
		}
	}
}

func TestPlataformaIssuesAbrirUmaVezEAuditar(t *testing.T) {
	c := setupIssues(t, true, nil)
	pedido := uuid.New()
	corpo := novaIssueCorpo(pedido, "Falha ao salvar o pedido", "Cliente maria@nitrous.test relatou, CPF 529.982.247-25. Ver @alguem e #3.")
	curto := novaIssueCorpo(pedido, "Falha ao salvar o pedido", "")
	curto["motivo"] = "curto"
	expect(t, c.dono.do("POST", "/v1/plataforma/issues", curto), 422)
	var numero float64
	for range 2 {
		r := c.dono.do("POST", "/v1/plataforma/issues", corpo)
		expect(t, r, 201)
		n := r.M()["numero"].(float64)
		if numero != 0 && n != numero {
			t.Fatalf("o mesmo pedido devolveu outra issue: %v e %v", numero, n)
		}
		numero = n
		if r.M()["url"] != "https://github.com/exemplo/repo/issues/101" {
			t.Fatalf("endereço: %s", r.Body)
		}
	}
	posts, textos := c.gh.quantas()
	if posts != 1 {
		t.Fatalf("issues criadas: %d", posts)
	}
	for _, proibido := range []string{"maria@", "529.982.247-25", "@alguem", "#3", "erro relatado em atendimento"} {
		if strings.Contains(textos, proibido) {
			t.Fatalf("o texto enviado ao GitHub contém %q: %s", proibido, textos)
		}
	}
	var n int
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'issue.abrir'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("auditoria: %d %v", n, err)
	}
	// a lista já traz a issue nova, sem esperar o cache vencer
	if got := numeros(c.lista(t, "")); got != "101" {
		t.Fatalf("lista depois de abrir: %q", got)
	}
}

func TestPlataformaIssuesConcorrenciaERespostaPerdida(t *testing.T) {
	c := setupIssues(t, true, nil)
	svc, ctx := c.h.app.Plataforma, context.Background()

	c.gh.mudar(func() { c.gh.demora = 300 * time.Millisecond })
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			_, _ = svc.AbrirIssue(ctx, "revisao", "achado-1", "Achado da revisão", "Texto", []string{"bug"})
		})
	}
	wg.Wait()
	c.gh.mudar(func() { c.gh.demora = 0 })
	if posts, _ := c.gh.quantas(); posts != 1 {
		t.Fatalf("chamadas simultâneas criaram %d issues", posts)
	}
	n, err := svc.AbrirIssue(ctx, "revisao", "achado-1", "Achado da revisão", "Texto", []string{"bug"})
	if err != nil || n != 101 {
		t.Fatalf("repetir devolve a existente: %d %v", n, err)
	}

	// o GitHub criou e a resposta se perdeu: a tentativa seguinte acha pela marca e não cria outra
	c.gh.mudar(func() { c.gh.perde = 1 })
	if _, err := svc.AbrirIssue(ctx, "revisao", "achado-2", "Outro achado", "Texto", nil); err == nil {
		t.Fatal("a resposta perdida é um erro para quem chamou")
	}
	// sem certeza do que houve, a reserva vale pelo prazo: repetir na hora não cria nem procura
	if _, err := svc.AbrirIssue(ctx, "revisao", "achado-2", "Outro achado", "Texto", nil); err == nil || !strings.Contains(err.Error(), "ainda não foi confirmada") {
		t.Fatalf("dentro do prazo da reserva: %v", err)
	}
	svc.Now = func() time.Time { return time.Now().Add(3 * time.Minute) }
	t.Cleanup(func() { svc.Now = time.Now })
	n, err = svc.AbrirIssue(ctx, "revisao", "achado-2", "Outro achado", "Texto", nil)
	if err != nil || n != 102 {
		t.Fatalf("depois da resposta perdida: %d %v", n, err)
	}
	if posts, _ := c.gh.quantas(); posts != 2 {
		t.Fatalf("a resposta perdida duplicou a issue: %d criações", posts)
	}
}

func TestPlataformaIssuesGitHubFora(t *testing.T) {
	c := setupIssues(t, true, nil)
	c.gh.mudar(func() { c.gh.fora = true })
	p := c.lista(t, "")
	if p["configurado"] != true || p["disponivel"] != false || p["atualizado_em"] != nil {
		t.Fatalf("sem nenhuma leitura: %v", p)
	}
	r := c.dono.do("POST", "/v1/plataforma/issues", novaIssueCorpo(uuid.New(), "Falha ao salvar", ""))
	expect(t, r, 409)
	if strings.Contains(string(r.Body), "SECRETO") || !strings.Contains(string(r.Body), "Não foi possível abrir a issue") {
		t.Fatalf("recusa: %s", r.Body)
	}
}

func TestPlataformaIssuesListaContinuaQuandoCriarFalha(t *testing.T) {
	c := setupIssues(t, true, nil)
	c.gh.mudar(func() {
		c.gh.issues = []map[string]any{issueFalsa(7, "Falha no pedido", "open", "", time.Now().UTC().Format(time.RFC3339), "", "bug")}
	})
	if got := numeros(c.lista(t, "")); got != "7" {
		t.Fatalf("primeira leitura: %q", got)
	}
	c.gh.mudar(func() { c.gh.recusaPost = http.StatusInternalServerError })
	expect(t, c.dono.do("POST", "/v1/plataforma/issues", novaIssueCorpo(uuid.New(), "Falha ao salvar", "")), 409)
	c.gh.mudar(func() { c.gh.fora = true })
	p := c.lista(t, "")
	if numeros(p) != "7" || p["disponivel"] != false || p["atualizado_em"] == nil {
		t.Fatalf("a última lista continua, com a data: %v", p)
	}
}

func TestPlataformaIssuesEsperaPedidaNaCriacao(t *testing.T) {
	c := setupIssues(t, true, nil)
	svc, ctx := c.h.app.Plataforma, context.Background()
	c.gh.mudar(func() { c.gh.recusaPost = http.StatusTooManyRequests })
	for k := range 3 {
		_, err := svc.AbrirIssue(ctx, "revisao", fmt.Sprintf("limite-%d", k), "Achado", "Texto", nil)
		if err == nil || !strings.Contains(err.Error(), "limitou temporariamente") {
			t.Fatalf("chamada %d: %v", k, err)
		}
	}
	c.gh.mu.Lock()
	defer c.gh.mu.Unlock()
	if c.gh.tentativas != 1 {
		t.Fatalf("dentro do Retry-After não se cria de novo: %d tentativas", c.gh.tentativas)
	}
}

func TestPlataformaIssuesRegraDoSentry(t *testing.T) {
	falso := &sentryFalso{projetos: map[string][]map[string]any{}, fora: map[string]bool{}}
	srv := httptest.NewServer(falso)
	t.Cleanup(srv.Close)
	c := setupIssues(t, true, func(cfg *config.Config) {
		cfg.Console.SentryURL, cfg.Console.SentryToken, cfg.Console.SentryOrg = srv.URL, "token-de-teste", "org"
		cfg.Console.SentryProj = "api"
	})
	prepararAvisos(t, c.h, "", "")
	inicio := time.Now().UTC().Truncate(time.Second)
	rodar, _ := relogio(t, c.h, inicio)
	novo := func(id string, quando time.Time) map[string]any {
		p := problema(id, "Falha de joana@nitrous.test ao salvar", "POST /v1/pedidos")
		p["firstSeen"], p["lastSeen"] = quando.Format(time.RFC3339), quando.Format(time.RFC3339)
		p["permalink"] = "https://sentry.nitrous.test/issues/4509876543210987/?project=1"
		return p
	}
	falso.mudar(func() { falso.projetos["api"] = []map[string]any{novo("API-1", inicio.Add(time.Minute))} })
	rodar(10 * time.Minute)
	if posts, _ := c.gh.quantas(); posts != 0 {
		t.Fatalf("a regra começa desligada: %d", posts)
	}

	r := c.dono.do("PUT", "/v1/plataforma/issues/regras", map[string]any{"sentry_abre_issue": true, "motivo": "abrir issue de erro novo"})
	expect(t, r, 200)
	ligada := inicio.Add(10 * time.Minute)
	lista := []map[string]any{novo("API-1", inicio.Add(time.Minute))} // visto antes de ligar: fica de fora
	aviso := novo("API-AVISO", ligada.Add(time.Minute))
	aviso["level"] = "warning"
	lista = append(lista, aviso)
	for i := range 7 {
		lista = append(lista, novo(fmt.Sprintf("API-N%d", i), ligada.Add(time.Duration(i+1)*time.Second)))
	}
	falso.mudar(func() { falso.projetos["api"] = lista })
	rodar(10 * time.Minute)
	posts, textos := c.gh.quantas()
	if posts != 5 {
		t.Fatalf("no máximo 5 por hora: %d", posts)
	}
	for _, proibido := range []string{"joana", "Falha de", "API-AVISO", "API-1", "project=1"} {
		if strings.Contains(textos, proibido) {
			t.Fatalf("a issue automática contém %q: %s", proibido, textos)
		}
	}
	for _, esperado := range []string{"sentry-id: API-N0", "https://sentry.nitrous.test/issues/4509876543210987/", "Erro no servidor: POST /v1/pedidos (API-N0)"} {
		if !strings.Contains(textos, esperado) {
			t.Fatalf("falta %q: %s", esperado, textos)
		}
	}
	rodar(10 * time.Minute)
	if posts, _ = c.gh.quantas(); posts != 5 {
		t.Fatalf("dentro da mesma hora: %d", posts)
	}
	rodar(time.Hour)
	if posts, _ = c.gh.quantas(); posts != 7 {
		t.Fatalf("na hora seguinte entram as duas restantes, sem repetir: %d", posts)
	}

	expect(t, c.dono.do("PUT", "/v1/plataforma/issues/regras", map[string]any{"sentry_abre_issue": false, "motivo": "desligar a regra agora"}), 200)
	falso.mudar(func() { falso.projetos["api"] = append(lista, novo("API-DEPOIS", ligada.Add(2*time.Hour))) })
	rodar(time.Hour)
	if posts, _ = c.gh.quantas(); posts != 7 {
		t.Fatalf("desligada não abre: %d", posts)
	}
}
