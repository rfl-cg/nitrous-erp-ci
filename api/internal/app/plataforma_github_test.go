package app_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

const (
	tokenLeituraGH = "ghp_leitura_somente_teste"
	tokenRodadasGH = "ghp_rodadas_somente_teste"
)

// ghFalso responde o que a tela «GitHub» lê. modo: ok, recusado (401), limite (403 sem saldo), quebrado (só exemplo/outro) ou
// sem-partes (a leitura dos trabalhos falha). repetir, quando não é zero, é a resposta ao pedido de repetição.
type ghFalso struct {
	mu       sync.Mutex
	modo     string
	repetir  int
	pedidos  []string // método, caminho e token
	chamadas map[string]int
}

func (g *ghFalso) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pedidos = append(g.pedidos, r.Method+" "+r.URL.Path+" "+strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	g.chamadas[r.URL.Path]++
	switch g.modo {
	case "recusado":
		w.WriteHeader(http.StatusUnauthorized)
		return
	case "limite":
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(http.StatusForbidden)
		return
	case "quebrado":
		if strings.HasPrefix(r.URL.Path, "/repos/exemplo/outro/") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
	}
	if g.modo == "sem-partes" && strings.HasSuffix(r.URL.Path, "/jobs") {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if g.repetir != 0 && r.Method == http.MethodPost {
		if g.repetir == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "600")
		}
		w.WriteHeader(g.repetir)
		return
	}
	corpo := ""
	switch r.URL.Path {
	case "/repos/exemplo/repo":
		corpo = `{"open_issues_count":3}`
	case "/repos/exemplo/repo/commits":
		corpo = `[{"html_url":"https://exemplo.invalid/c/1","commit":{"message":"Corrige o recebimento\n\ndetalhe","committer":{"date":"2026-01-10T12:00:00Z"}}}]`
	case "/repos/exemplo/repo/pulls":
		corpo = `[{"number":7,"title":"Junta o pacote","html_url":"javascript:alert(1)","updated_at":"2026-01-10T12:00:00Z","head":{"ref":"pacote/x"}}]`
	case "/repos/exemplo/repo/branches":
		corpo = `[{"name":"main"},{"name":"pacote/x"}]`
	case "/repos/exemplo/testes/actions/runs":
		corpo = `{"workflow_runs":[
			{"id":3,"name":"E2E em partes","display_title":"Lote completo","head_branch":"lote","path":".github/workflows/e2e-partes.yml","status":"in_progress","run_attempt":1,"run_started_at":"2026-01-10T12:00:00Z","updated_at":"2026-01-10T12:05:00Z","html_url":"https://exemplo.invalid/r/3"},
			{"id":2,"name":"E2E em foco","display_title":"Pacote","head_branch":"foco","path":".github/workflows/e2e-foco.yml","status":"completed","conclusion":"failure","run_attempt":1,"run_started_at":"2026-01-10T11:00:00Z","updated_at":"2026-01-10T11:18:00Z","html_url":"https://exemplo.invalid/r/2"},
			{"id":1,"name":"Go em partes","display_title":"Lote anterior","head_branch":"lote","path":".github/workflows/go-partes.yml","status":"completed","conclusion":"success","run_attempt":1,"run_started_at":"2026-01-10T09:00:00Z","updated_at":"2026-01-10T10:00:00Z","html_url":"https://exemplo.invalid/r/1"}]}`
	case "/repos/exemplo/outro/actions/runs":
		corpo = `{"workflow_runs":[]}`
	case "/repos/exemplo/testes/actions/runs/3/jobs":
		corpo = `{"jobs":[{"name":"parte 1","status":"completed","conclusion":"success"},{"name":"parte 2","status":"in_progress"},{"name":"parte 3","status":"in_progress"}]}`
	case "/repos/exemplo/testes/actions/runs/2/jobs":
		corpo = `{"jobs":[{"name":"celular","status":"completed","conclusion":"failure"},{"name":"desktop","status":"completed","conclusion":"success"},{"name":"extra","status":"completed","conclusion":"skipped"}]}`
	case "/repos/exemplo/testes/actions/runs/1/jobs":
		corpo = `{"jobs":[{"name":"outros","status":"completed","conclusion":"success"}]}`
	case "/repos/exemplo/testes/actions/runs/2/rerun-failed-jobs":
		w.WriteHeader(http.StatusCreated)
		return
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = w.Write([]byte(corpo))
}

func setupGitHub(t *testing.T, modo string, mod func(*config.Config)) (*harness, *client, *ghFalso) {
	t.Helper()
	g := &ghFalso{modo: modo, chamadas: map[string]int{}}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.GitHubAPIURL, c.Console.GitHubRepo = srv.URL, "exemplo/repo"
		c.Console.GitHubReadToken, c.Console.GitHubCIToken = tokenLeituraGH, tokenRodadasGH
		c.Console.GitHubCIRepos = []string{"exemplo/testes", "exemplo/outro"}
		if mod != nil {
			mod(c)
		}
	})
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes`); err != nil {
		t.Fatal(err)
	}
	return h, donoComDuasEtapas(t, h), g
}

func semToken(t *testing.T, onde, texto string) {
	t.Helper()
	if strings.Contains(texto, tokenLeituraGH) || strings.Contains(texto, tokenRodadasGH) {
		t.Fatalf("token em %s", onde)
	}
}

func TestPlataformaGitHubPainel(t *testing.T) {
	pasta := t.TempDir()
	for nome, idade := range map[string]time.Duration{"nitrous-github-2026-01-09.tar.gpg": 30 * time.Hour, "nitrous-github-2026-01-10.tar.gpg": time.Hour, "outro.txt": 0} {
		arq := filepath.Join(pasta, nome)
		if err := os.WriteFile(arq, nil, 0o000); err != nil { // sem permissão de leitura: a tela só olha nome e data
			t.Fatal(err)
		}
		quando := time.Now().Add(-idade)
		if err := os.Chtimes(arq, quando, quando); err != nil {
			t.Fatal(err)
		}
	}
	_, dono, g := setupGitHub(t, "ok", func(c *config.Config) { c.Console.BackupGitHubDir = pasta })
	r := dono.do("GET", "/v1/plataforma/github", nil)
	expect(t, r, 200)
	semToken(t, "resposta", string(r.Body))
	v := r.M()
	bloco := func(nome string) map[string]any { return v[nome].(map[string]any) }
	itens := func(nome string) []any { return bloco(nome)["itens"].([]any) }
	commit := itens("commits")[0].(map[string]any)
	if commit["titulo"] != "Corrige o recebimento" || len(itens("ramos")) != 1 || bloco("issues")["total"] != float64(2) {
		t.Fatalf("código: %s", r.Body)
	}
	if _, ok := itens("pull_requests")[0].(map[string]any)["link"]; ok {
		t.Fatal("link que não é https não pode ir para a tela")
	}
	repo := v["repositorios_de_teste"].([]any)[0].(map[string]any)
	rodadas := repo["rodadas"].([]any)
	falha := rodadas[1].(map[string]any)
	if repo["vagas_em_uso"] != float64(2) || repo["vagas"] != float64(20) || repo["rodadas_em_andamento"] != float64(1) || len(rodadas) != 3 ||
		falha["estado"] != "com_falha" || falha["partes_total"] != float64(2) || falha["partes_aprovadas"] != float64(1) || falha["pode_repetir"] != true ||
		falha["falhas"].([]any)[0] != "celular" || falha["duracao_segundos"] != float64(18*60) {
		t.Fatalf("rodadas: %s", r.Body)
	}
	completas := v["rodadas_completas"].([]any)
	if len(completas) != 1 || completas[0].(map[string]any)["duracao_segundos"] != float64(3600) || completas[0].(map[string]any)["partes_total"] != float64(1) {
		t.Fatalf("rodadas completas (a de foco não conta): %s", r.Body)
	}
	copia := bloco("copia")
	if copia["arquivo"] != "nitrous-github-2026-01-10.tar.gpg" || copia["atrasada"] != false {
		t.Fatalf("cópia: %v", copia)
	}
	// atualizar a tela não volta ao GitHub
	antes := len(g.pedidos)
	expect(t, dono.do("GET", "/v1/plataforma/github", nil), 200)
	if len(g.pedidos) != antes {
		t.Fatalf("cache: %d pedidos novos", len(g.pedidos)-antes)
	}
}

func TestPlataformaGitHubFalhas(t *testing.T) {
	var logs bytes.Buffer
	antigo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(antigo) })

	for _, modo := range []string{"recusado", "limite"} {
		_, dono, g := setupGitHub(t, modo, nil)
		r := dono.do("GET", "/v1/plataforma/github", nil)
		expect(t, r, 200)
		semToken(t, "resposta", string(r.Body))
		for _, nome := range []string{"commits", "pull_requests", "ramos", "issues"} {
			b := r.M()[nome].(map[string]any)
			if b["configurado"] != true || b["disponivel"] != false {
				t.Fatalf("%s %s: %v", modo, nome, b)
			}
		}
		antes := len(g.pedidos)
		expect(t, dono.do("GET", "/v1/plataforma/github", nil), 200)
		if len(g.pedidos) != antes {
			t.Fatalf("%s: atualizar logo depois não volta ao GitHub: %v", modo, g.pedidos[antes:])
		}
	}

	// um repositório de teste fora do ar não esconde o outro nem o código
	_, dono, _ := setupGitHub(t, "quebrado", nil)
	r := dono.do("GET", "/v1/plataforma/github", nil)
	expect(t, r, 200)
	repos := r.M()["repositorios_de_teste"].([]any)
	if repos[0].(map[string]any)["disponivel"] != true || repos[1].(map[string]any)["disponivel"] != false || r.M()["commits"].(map[string]any)["disponivel"] != true {
		t.Fatalf("um repositório fora: %s", r.Body)
	}

	// a falha ao ler as partes não derruba a lista de rodadas e marca as vagas como parciais
	_, semPartes, _ := setupGitHub(t, "sem-partes", nil)
	r = semPartes.do("GET", "/v1/plataforma/github", nil)
	expect(t, r, 200)
	repo := r.M()["repositorios_de_teste"].([]any)[0].(map[string]any)
	if repo["disponivel"] != true || len(repo["rodadas"].([]any)) != 3 || repo["vagas_parcial"] != true {
		t.Fatalf("sem as partes: %s", r.Body)
	}
	semToken(t, "log", logs.String())
}

func TestPlataformaGitHubCopiaAtrasada(t *testing.T) {
	pasta := t.TempDir()
	arq := filepath.Join(pasta, "nitrous-github-antiga.tar.gpg")
	if err := os.WriteFile(arq, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	quando := time.Now().Add(-50 * time.Hour)
	if err := os.Chtimes(arq, quando, quando); err != nil {
		t.Fatal(err)
	}
	_, dono, _ := setupGitHub(t, "ok", func(c *config.Config) { c.Console.BackupGitHubDir = pasta })
	r := dono.do("GET", "/v1/plataforma/github", nil)
	expect(t, r, 200)
	if copia := r.M()["copia"].(map[string]any); copia["atrasada"] != true {
		t.Fatalf("cópia com mais de 48 h: %v", copia)
	}
}

func TestPlataformaGitHubSemConfiguracao(t *testing.T) {
	_, dono, g := setupGitHub(t, "ok", func(c *config.Config) {
		c.Console.GitHubReadToken, c.Console.GitHubCIToken, c.Console.GitHubCIRepos = "", "", nil
	})
	r := dono.do("GET", "/v1/plataforma/github", nil)
	expect(t, r, 200)
	for _, nome := range []string{"commits", "testes", "copia"} {
		if b := r.M()[nome].(map[string]any); b["configurado"] != false || len(b["falta"].([]any)) == 0 {
			t.Fatalf("%s: %v", nome, b)
		}
	}
	if len(g.pedidos) != 0 {
		t.Fatalf("sem token nada sai: %v", g.pedidos)
	}
}

func TestPlataformaGitHubRepetir(t *testing.T) {
	h, dono, g := setupGitHub(t, "ok", nil)
	outro, _ := h.empresa("Empresa Comum")
	rota := "/v1/plataforma/github/rodadas/exemplo/testes/2/repetir"
	motivo := map[string]any{"motivo": "Falha de rede no executor"}
	expect(t, h.anon().do("POST", rota, motivo), 401)
	expect(t, outro.do("POST", rota, motivo), 404)
	expect(t, outro.do("GET", "/v1/plataforma/github", nil), 404)
	expect(t, dono.do("POST", "/v1/plataforma/github/rodadas/exemplo/repo/2/repetir", motivo), 404) // fora da lista de repositórios de teste
	expect(t, dono.do("POST", rota, map[string]any{"motivo": "curto"}), 422)
	enviados := func() (n int) {
		for _, p := range g.pedidos {
			if strings.HasPrefix(p, "POST ") {
				if !strings.HasSuffix(p, " "+tokenRodadasGH) {
					t.Fatalf("a repetição usa o token próprio: %s", strings.TrimSuffix(p, tokenLeituraGH))
				}
				n++
			}
		}
		return n
	}
	if enviados() != 0 {
		t.Fatal("pedido recusado não sai para o GitHub")
	}
	expect(t, dono.do("POST", rota, motivo), 204)
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'github.repetir_falha' AND motivo = $1 AND alvo_nome = 'exemplo/testes nº 2'`,
		motivo["motivo"]).Scan(&n); err != nil || n != 1 || enviados() != 1 {
		t.Fatalf("auditoria %d, enviados %d, %v", n, enviados(), err)
	}

	// recusas do GitHub: o limite por último, porque o cliente passa a esperar
	for _, caso := range [][2]int{{http.StatusNotFound, 404}, {http.StatusForbidden, 409}, {http.StatusTooManyRequests, 429}} {
		g.mu.Lock()
		g.repetir = caso[0]
		g.mu.Unlock()
		expect(t, dono.do("POST", rota, motivo), caso[1])
	}

	// sem o token de repetição não há botão nem chamada
	_, semCI, g2 := setupGitHub(t, "ok", func(c *config.Config) { c.Console.GitHubCIToken = "" })
	r := semCI.do("GET", "/v1/plataforma/github", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), `"pode_repetir":true`) {
		t.Fatal("sem token de repetição não há botão")
	}
	antes := len(g2.pedidos)
	expect(t, semCI.do("POST", rota, motivo), 409)
	if len(g2.pedidos) != antes {
		t.Fatal("sem token não chama o GitHub")
	}
}
