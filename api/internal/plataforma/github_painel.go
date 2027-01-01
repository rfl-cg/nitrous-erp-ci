package plataforma

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/github"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// ---------- Tela «GitHub» do console: o que entrou, o que está em teste e a cópia de segurança ----------
// Só leitura, com cache no processo: abrir ou atualizar a tela não vira uma chamada por rodada. Cada fonte tem o próprio cache; a
// falha de uma mantém o último resultado bom e não esconde as outras. Os tokens nunca entram em resposta, log nem erro.

const (
	validadeRodadas      = time.Minute
	validadeCodigoGitHub = 5 * time.Minute
	prazoGitHub          = 25 * time.Second
	// vagasPorRepo é o limite de trabalhos simultâneos de um repositório no plano gratuito do GitHub.
	vagasPorRepo      = 20
	commitsNaTela     = 15
	rodadasConcluidas = 10 // concluídas mais recentes, com as partes lidas
	rodadasCorrendo   = 20 // teto das em andamento com as partes lidas
	completasNaTela   = 8
	partesGuardadas   = 500
	copiaAtrasada     = 48 * time.Hour // a cópia é diária
)

// reCopia é o nome que o roteiro de cópia grava; o arquivo nunca é aberto.
var reCopia = regexp.MustCompile(`^nitrous-github-.*\.tar\.gpg$`)

// GitHubLeitura é o estado de uma fonte: sem configuração, sem resposta (com o último resultado bom) ou em dia.
type GitHubLeitura struct {
	Configurado  bool       `json:"configurado"`
	Disponivel   bool       `json:"disponivel" doc:"false: a última leitura falhou; os itens são os da última leitura boa"`
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty" doc:"Última leitura boa"`
	Falta        []string   `json:"falta" doc:"Variáveis do servidor que faltam"`
}

type GitHubCommit struct {
	Titulo string    `json:"titulo"`
	Em     time.Time `json:"em"`
	Link   string    `json:"link,omitempty"`
}

type GitHubCommits struct {
	GitHubLeitura
	Itens []GitHubCommit `json:"itens"`
}

type GitHubPR struct {
	Numero       int       `json:"numero"`
	Titulo       string    `json:"titulo"`
	Ramo         string    `json:"ramo"`
	Rascunho     bool      `json:"rascunho"`
	AtualizadoEm time.Time `json:"atualizado_em"`
	Link         string    `json:"link,omitempty"`
}

type GitHubPRs struct {
	GitHubLeitura
	Itens []GitHubPR `json:"itens"`
	Mais  bool       `json:"mais" doc:"Há mais do que os listados"`
}

type GitHubRamo struct {
	Nome string `json:"nome"`
	Link string `json:"link,omitempty"`
}

type GitHubRamos struct {
	GitHubLeitura
	Itens []GitHubRamo `json:"itens"`
	Mais  bool         `json:"mais" doc:"Há mais do que os listados"`
}

type GitHubIssuesAbertas struct {
	GitHubLeitura
	Total *int   `json:"total,omitempty" doc:"Ausente quando não é possível contar (sem leitura ou lista de pull requests incompleta)"`
	Link  string `json:"link,omitempty"`
}

type GitHubRodada struct {
	ID             int64     `json:"id"`
	Nome           string    `json:"nome"`
	Fluxo          string    `json:"fluxo"`
	Ramo           string    `json:"ramo"`
	Estado         string    `json:"estado" enum:"na_fila,em_andamento,aprovada,com_falha,cancelada,outra"`
	PartesTotal    int       `json:"partes_total"`
	PartesOK       int       `json:"partes_aprovadas"`
	Falhas         []string  `json:"falhas" doc:"Nomes das partes que falharam"`
	IniciadaEm     time.Time `json:"iniciada_em"`
	DuracaoSegundo int       `json:"duracao_segundos"`
	Link           string    `json:"link,omitempty"`
	PodeRepetir    bool      `json:"pode_repetir"`
}

type GitHubRepoRodadas struct {
	GitHubLeitura
	Repositorio  string         `json:"repositorio"`
	Link         string         `json:"link"`
	VagasEmUso   int            `json:"vagas_em_uso" doc:"Trabalhos em execução neste repositório"`
	VagasParcial bool           `json:"vagas_parcial" doc:"true: faltaram as partes de alguma rodada em andamento"`
	Vagas        int            `json:"vagas"`
	Rodadas      []GitHubRodada `json:"rodadas"`
	RodadasTodas int            `json:"rodadas_em_andamento" doc:"Rodadas na fila ou em execução"`
}

type GitHubRodadaCompleta struct {
	Repositorio    string    `json:"repositorio"`
	Nome           string    `json:"nome"`
	Em             time.Time `json:"em"`
	DuracaoSegundo int       `json:"duracao_segundos"`
	Aprovada       bool      `json:"aprovada"`
	PartesTotal    int       `json:"partes_total" doc:"0 = não lidas"`
	PartesOK       int       `json:"partes_aprovadas"`
	Link           string    `json:"link,omitempty"`
}

type GitHubCopia struct {
	Configurado bool       `json:"configurado"`
	Disponivel  bool       `json:"disponivel" doc:"false: a pasta não pôde ser lida"`
	Falta       []string   `json:"falta"`
	Arquivo     string     `json:"arquivo,omitempty"`
	Em          *time.Time `json:"em,omitempty"`
	Atrasada    bool       `json:"atrasada" doc:"A cópia mais nova tem mais de 48 horas"`
}

// GitHubPainel é a resposta da tela.
type GitHubPainel struct {
	Repositorio  string                 `json:"repositorio"`
	Link         string                 `json:"link,omitempty"`
	Commits      GitHubCommits          `json:"commits"`
	PullRequests GitHubPRs              `json:"pull_requests"`
	Ramos        GitHubRamos            `json:"ramos"`
	Issues       GitHubIssuesAbertas    `json:"issues"`
	Testes       GitHubLeitura          `json:"testes" doc:"Configuração das rodadas de teste"`
	Repositorios []GitHubRepoRodadas    `json:"repositorios_de_teste"`
	Completas    []GitHubRodadaCompleta `json:"rodadas_completas" doc:"Da mais nova para a mais antiga"`
	Copia        GitHubCopia            `json:"copia"`
}

// GitHubRepetirEntrada é o pedido de repetir o que falhou numa rodada.
type GitHubRepetirEntrada struct {
	Motivo string `json:"motivo" maxLength:"300"`
}

// ---------- cache ----------

// guardado é a última leitura de uma fonte. Uma leitura por vez: quem chega durante ela recebe o resultado dela.
type guardado[T any] struct {
	mu         sync.Mutex
	em, lidoEm time.Time // última tentativa e última leitura boa
	dados      T
	erro       error       // da última tentativa; nil = leitura boa
	vencido    atomic.Bool // pede leitura nova sem esperar a trava
}

func (g *guardado[T]) ler(ctx context.Context, agora func() time.Time, validade time.Duration, fonte string, f func(context.Context) (T, error)) (T, GitHubLeitura) {
	dados, l, _ := g.lerComErro(ctx, agora, validade, fonte, f)
	return dados, l
}

// lerComErro é o ler para a tela que explica o motivo da falha: devolve também o erro da última tentativa.
func (g *guardado[T]) lerComErro(ctx context.Context, agora func() time.Time, validade time.Duration, fonte string, f func(context.Context) (T, error)) (T, GitHubLeitura, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.vencido.Swap(false) || g.em.IsZero() || agora().Sub(g.em) >= validade {
		// quem pediu pode desistir: a leitura segue e fica guardada
		c, cancela := context.WithTimeout(context.WithoutCancel(ctx), prazoGitHub)
		defer cancela()
		dados, err := f(c)
		g.em, g.erro = agora(), err
		if err != nil {
			slog.WarnContext(ctx, "console: leitura externa indisponível", "fonte", fonte, "err", err)
			g.em = g.em.Add(time.Minute - validade) // tenta de novo em 1 minuto; o limite de uso quem segura é o cliente
		} else {
			g.dados, g.lidoEm = dados, g.em
		}
	}
	l := GitHubLeitura{Configurado: true, Disponivel: g.erro == nil, Falta: []string{}}
	if !g.lidoEm.IsZero() {
		t := g.lidoEm
		l.AtualizadoEm = &t
	}
	return g.dados, l, g.erro
}

// expirar faz a próxima consulta ir ao GitHub, sem esperar uma leitura em curso.
func (g *guardado[T]) expirar() { g.vencido.Store(true) }

type lista[T any] struct {
	itens []T
	mais  bool
}

type partesRodada struct {
	total, ok, correndo int
	falhas              []string
}

type rodadasRepo struct {
	rodadas   []GitHubRodada
	completas []GitHubRodadaCompleta
	emUso     int
	correndo  int
	parcial   bool // faltaram as partes de alguma rodada em andamento: as vagas em uso estão incompletas
}

// memoriaGitHub é o que o Service guarda desta tela.
type memoriaGitHub struct {
	uma     sync.Once
	leitura *github.Cliente
	repetir *github.Cliente
	commits guardado[[]GitHubCommit]
	prs     guardado[lista[GitHubPR]]
	ramos   guardado[lista[GitHubRamo]]
	abertas guardado[int] // issues e pull requests abertos, como o GitHub conta
	mu      sync.Mutex    // repos e partes
	repos   map[string]*guardado[rodadasRepo]
	partes  map[string]partesRodada // rodada concluída não muda: lida uma vez
}

func (s *Service) memoriaDoGitHub() *memoriaGitHub {
	m := &s.github
	m.uma.Do(func() {
		novo := func(token string) *github.Cliente {
			return &github.Cliente{Token: token, Base: s.cfg.GitHubAPIURL, PermitirLocal: s.env != "prod"}
		}
		m.leitura, m.repetir = novo(s.cfg.GitHubReadToken), novo(s.cfg.GitHubCIToken)
		m.repos, m.partes = map[string]*guardado[rodadasRepo]{}, map[string]partesRodada{}
	})
	return m
}

func (m *memoriaGitHub) repo(nome string) *guardado[rodadasRepo] {
	m.mu.Lock()
	defer m.mu.Unlock()
	g := m.repos[nome]
	if g == nil {
		g = &guardado[rodadasRepo]{}
		m.repos[nome] = g
	}
	return g
}

func faltaDe(pares ...string) []string {
	falta := []string{}
	for i := 0; i+1 < len(pares); i += 2 {
		if pares[i+1] == "" {
			falta = append(falta, pares[i])
		}
	}
	return falta
}

func linkSeguro(l string) string {
	if rede.EhHTTPS(l) {
		return l
	}
	return ""
}

func linkRepo(repo, resto string) string { return "https://github.com/" + repo + resto }

// ---------- painel ----------

// GitHub devolve a tela: código do repositório principal, rodadas dos repositórios de teste e a cópia de segurança.
func (s *Service) GitHub(ctx context.Context) (GitHubPainel, error) {
	if _, err := s.Dono(ctx); err != nil {
		return GitHubPainel{}, err
	}
	m := s.memoriaDoGitHub()
	repo := s.cfg.GitHubRepo
	p := GitHubPainel{Repositorio: repo, Repositorios: []GitHubRepoRodadas{}, Completas: []GitHubRodadaCompleta{}}
	p.Commits.Itens, p.PullRequests.Itens, p.Ramos.Itens = []GitHubCommit{}, []GitHubPR{}, []GitHubRamo{}
	var wg sync.WaitGroup
	paralelo := func(f func()) {
		wg.Add(1)
		jobs.Go(ctx, "console: leitura do GitHub", func() {
			defer wg.Done()
			f()
		})
	}

	falta := faltaDe("NITROUS_GITHUB_READ_TOKEN", s.cfg.GitHubReadToken, "NITROUS_GITHUB_ISSUES_REPO", repo)
	semCodigo := GitHubLeitura{Falta: falta}
	p.Commits.GitHubLeitura, p.PullRequests.GitHubLeitura, p.Ramos.GitHubLeitura, p.Issues.GitHubLeitura = semCodigo, semCodigo, semCodigo, semCodigo
	var abertas int
	if len(falta) == 0 {
		p.Link = linkRepo(repo, "")
		p.Issues.Link = linkRepo(repo, "/issues")
		paralelo(func() {
			v, l := m.commits.ler(ctx, s.Now, validadeCodigoGitHub, "commits", func(c context.Context) ([]GitHubCommit, error) { return lerCommits(c, m.leitura, repo) })
			p.Commits.GitHubLeitura = l
			p.Commits.Itens = append(p.Commits.Itens, v...)
		})
		paralelo(func() {
			v, l := m.prs.ler(ctx, s.Now, validadeCodigoGitHub, "pull requests", func(c context.Context) (lista[GitHubPR], error) { return lerPRs(c, m.leitura, repo) })
			p.PullRequests.GitHubLeitura, p.PullRequests.Mais = l, v.mais
			p.PullRequests.Itens = append(p.PullRequests.Itens, v.itens...)
		})
		paralelo(func() {
			v, l := m.ramos.ler(ctx, s.Now, validadeCodigoGitHub, "ramos", func(c context.Context) (lista[GitHubRamo], error) { return lerRamos(c, m.leitura, repo) })
			p.Ramos.GitHubLeitura, p.Ramos.Mais = l, v.mais
			p.Ramos.Itens = append(p.Ramos.Itens, v.itens...)
		})
		paralelo(func() {
			abertas, p.Issues.GitHubLeitura = m.abertas.ler(ctx, s.Now, validadeCodigoGitHub, "issues", func(c context.Context) (int, error) {
				var r struct {
					Abertas int `json:"open_issues_count"`
				}
				_, err := m.leitura.Get(c, repo, "", nil, &r)
				return r.Abertas, err
			})
		})
	}

	repos := s.cfg.GitHubCIRepos
	p.Testes = GitHubLeitura{Falta: faltaDe("NITROUS_GITHUB_READ_TOKEN", s.cfg.GitHubReadToken, "NITROUS_GITHUB_CI_REPOS", strings.Join(repos, ","))}
	var lidos []rodadasRepo
	if len(p.Testes.Falta) == 0 {
		p.Testes.Configurado, p.Testes.Disponivel = true, true
		p.Repositorios = make([]GitHubRepoRodadas, len(repos))
		lidos = make([]rodadasRepo, len(repos))
		for i, r := range repos {
			paralelo(func() {
				v, l := m.repo(r).ler(ctx, s.Now, validadeRodadas, "rodadas de "+r, func(c context.Context) (rodadasRepo, error) { return s.lerRodadas(c, r) })
				lidos[i] = v
				p.Repositorios[i] = GitHubRepoRodadas{GitHubLeitura: l, Repositorio: r, Link: linkRepo(r, "/actions"), Vagas: vagasPorRepo,
					VagasEmUso: v.emUso, VagasParcial: v.parcial, RodadasTodas: v.correndo, Rodadas: append([]GitHubRodada{}, v.rodadas...)}
			})
		}
	}
	wg.Wait()

	// issues abertas: o GitHub conta os pull requests junto
	if p.Issues.AtualizadoEm != nil && p.PullRequests.AtualizadoEm != nil && !p.PullRequests.Mais {
		n := max(abertas-len(p.PullRequests.Itens), 0)
		p.Issues.Total = &n
	}
	for _, v := range lidos {
		p.Completas = append(p.Completas, v.completas...)
	}
	slices.SortStableFunc(p.Completas, func(a, b GitHubRodadaCompleta) int { return b.Em.Compare(a.Em) })
	p.Completas = p.Completas[:min(len(p.Completas), completasNaTela)]
	p.Copia = s.copiaDoGitHub()
	return p, nil
}

// ---------- leituras ----------

func lerCommits(ctx context.Context, c *github.Cliente, repo string) ([]GitHubCommit, error) {
	var js []struct {
		HTMLURL string `json:"html_url"`
		Commit  struct {
			Message   string `json:"message"`
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if _, err := c.Get(ctx, repo, "/commits", url.Values{"sha": {"main"}, "per_page": {strconv.Itoa(commitsNaTela)}}, &js); err != nil {
		return nil, err
	}
	out := make([]GitHubCommit, 0, len(js))
	for _, j := range js {
		titulo, _, _ := strings.Cut(j.Commit.Message, "\n")
		out = append(out, GitHubCommit{Titulo: texto.Reticencias(titulo, 200), Em: j.Commit.Committer.Date, Link: linkSeguro(j.HTMLURL)})
	}
	return out, nil
}

func lerPRs(ctx context.Context, c *github.Cliente, repo string) (lista[GitHubPR], error) {
	var js []struct {
		Number    int       `json:"number"`
		Title     string    `json:"title"`
		Draft     bool      `json:"draft"`
		HTMLURL   string    `json:"html_url"`
		UpdatedAt time.Time `json:"updated_at"`
		Head      struct {
			Ref string `json:"ref"`
		} `json:"head"`
	}
	r, err := c.Get(ctx, repo, "/pulls", url.Values{"state": {"open"}, "per_page": {"100"}, "sort": {"updated"}, "direction": {"desc"}}, &js)
	if err != nil {
		return lista[GitHubPR]{}, err
	}
	out := lista[GitHubPR]{mais: r.Proxima != ""}
	for _, j := range js {
		out.itens = append(out.itens, GitHubPR{Numero: j.Number, Titulo: texto.Reticencias(j.Title, 200), Ramo: j.Head.Ref, Rascunho: j.Draft, AtualizadoEm: j.UpdatedAt, Link: linkSeguro(j.HTMLURL)})
	}
	return out, nil
}

func lerRamos(ctx context.Context, c *github.Cliente, repo string) (lista[GitHubRamo], error) {
	var js []struct {
		Name string `json:"name"`
	}
	r, err := c.Get(ctx, repo, "/branches", url.Values{"per_page": {"100"}}, &js)
	if err != nil {
		return lista[GitHubRamo]{}, err
	}
	out := lista[GitHubRamo]{mais: r.Proxima != ""}
	for _, j := range js {
		if j.Name != "main" {
			out.itens = append(out.itens, GitHubRamo{Nome: j.Name, Link: linkRepo(repo, "/tree/"+(&url.URL{Path: j.Name}).EscapedPath())})
		}
	}
	return out, nil
}

type rodadaJSON struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	DisplayTitle string    `json:"display_title"`
	HeadBranch   string    `json:"head_branch"`
	Path         string    `json:"path"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	RunAttempt   int       `json:"run_attempt"`
	StartedAt    time.Time `json:"run_started_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	HTMLURL      string    `json:"html_url"`
}

// completa: a suíte inteira (os fluxos «…-partes.yml» e a CI), e não as rodadas de foco de uma tarefa.
func (r rodadaJSON) completa() bool {
	arquivo, _, _ := strings.Cut(r.Path, "@") // o caminho pode vir com «@refs/heads/…»
	nome := path.Base(arquivo)
	return nome == "ci.yml" || strings.HasSuffix(nome, "-partes.yml")
}

func (r rodadaJSON) estado() string {
	if r.Status != "completed" {
		if r.Status == "in_progress" {
			return "em_andamento"
		}
		return "na_fila"
	}
	switch r.Conclusion {
	case "success":
		return "aprovada"
	case "failure", "timed_out", "startup_failure":
		return "com_falha"
	case "cancelled":
		return "cancelada"
	}
	return "outra"
}

// lerPartes lê os trabalhos da rodada; a concluída fica guardada e não é pedida de novo.
func (s *Service) lerPartes(ctx context.Context, repo string, r rodadaJSON) (partesRodada, error) {
	m := s.memoriaDoGitHub()
	chave := repo + "/" + strconv.FormatInt(r.ID, 10) + "/" + strconv.Itoa(r.RunAttempt)
	concluida := r.Status == "completed"
	if concluida {
		m.mu.Lock()
		p, ok := m.partes[chave]
		m.mu.Unlock()
		if ok {
			return p, nil
		}
	}
	var js struct {
		Jobs []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"jobs"`
	}
	if _, err := m.leitura.Get(ctx, repo, "/actions/runs/"+strconv.FormatInt(r.ID, 10)+"/jobs", url.Values{"per_page": {"100"}, "filter": {"latest"}}, &js); err != nil {
		return partesRodada{}, err
	}
	p := partesRodada{falhas: []string{}}
	for _, j := range js.Jobs {
		if j.Conclusion == "skipped" {
			continue
		}
		p.total++
		switch {
		case j.Status == "in_progress":
			p.correndo++
		case j.Conclusion == "success":
			p.ok++
		case j.Conclusion == "failure" || j.Conclusion == "timed_out":
			p.falhas = append(p.falhas, texto.Reticencias(j.Name, 120))
		}
	}
	if concluida {
		m.mu.Lock()
		if len(m.partes) >= partesGuardadas {
			m.partes = map[string]partesRodada{}
		}
		m.partes[chave] = p
		m.mu.Unlock()
	}
	return p, nil
}

// lerRodadas lê um repositório de teste: a lista de rodadas e, só das em andamento e das últimas concluídas, as partes.
func (s *Service) lerRodadas(ctx context.Context, repo string) (rodadasRepo, error) {
	var js struct {
		Runs []rodadaJSON `json:"workflow_runs"`
	}
	if _, err := s.memoriaDoGitHub().leitura.Get(ctx, repo, "/actions/runs", url.Values{"per_page": {"100"}}, &js); err != nil {
		return rodadasRepo{}, err
	}
	out := rodadasRepo{}
	correndo, concluidas, completas := 0, 0, 0
	for _, r := range js.Runs {
		if r.Status == "completed" && r.Conclusion == "skipped" {
			continue
		}
		viva := r.Status != "completed"
		naLista := viva && correndo < rodadasCorrendo || !viva && concluidas < rodadasConcluidas
		completa := !viva && r.completa() && r.Conclusion != "cancelled" && completas < completasNaTela
		if viva {
			correndo++
		} else {
			concluidas++
		}
		var p partesRodada
		// da completa fora da lista, só a mais nova tem as partes lidas
		if naLista || completa && completas == 0 {
			lidas, err := s.lerPartes(ctx, repo, r)
			if err != nil {
				// a rodada continua na lista, sem as partes; a próxima leitura tenta de novo
				slog.WarnContext(ctx, "console: partes da rodada no GitHub", "repo", repo, "err", err)
				out.parcial = out.parcial || viva
			} else {
				p = lidas
			}
		}
		nome := r.DisplayTitle
		if nome == "" {
			nome = r.Name
		}
		duracao := 0
		if !r.StartedAt.IsZero() {
			fim := r.UpdatedAt
			if viva {
				fim = s.Now()
			}
			duracao = max(int(fim.Sub(r.StartedAt)/time.Second), 0)
		}
		if completa {
			completas++
			out.completas = append(out.completas, GitHubRodadaCompleta{Repositorio: repo, Nome: texto.Reticencias(nome, 160), Em: r.StartedAt, DuracaoSegundo: duracao,
				Aprovada: r.Conclusion == "success", PartesTotal: p.total, PartesOK: p.ok, Link: linkSeguro(r.HTMLURL)})
		}
		if !naLista {
			continue
		}
		out.emUso += p.correndo
		estado := r.estado()
		out.rodadas = append(out.rodadas, GitHubRodada{ID: r.ID, Nome: texto.Reticencias(nome, 160), Fluxo: r.Name, Ramo: r.HeadBranch, Estado: estado,
			PartesTotal: p.total, PartesOK: p.ok, Falhas: append([]string{}, p.falhas...), IniciadaEm: r.StartedAt, DuracaoSegundo: duracao,
			Link: linkSeguro(r.HTMLURL), PodeRepetir: s.cfg.GitHubCIToken != "" && estado == "com_falha"})
	}
	out.correndo = correndo
	return out, nil
}

// copiaDoGitHub olha só o nome e a data das cópias na pasta montada para leitura.
func (s *Service) copiaDoGitHub() GitHubCopia {
	c := GitHubCopia{Falta: faltaDe("NITROUS_CONSOLE_BACKUP_GITHUB_DIR", s.cfg.BackupGitHubDir)}
	if len(c.Falta) > 0 {
		return c
	}
	c.Configurado = true
	itens, err := os.ReadDir(s.cfg.BackupGitHubDir)
	if err != nil {
		return c
	}
	c.Disponivel = true
	for _, e := range itens {
		if !reCopia.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil || (c.Em != nil && !info.ModTime().After(*c.Em)) {
			continue
		}
		t := info.ModTime()
		c.Arquivo, c.Em = e.Name(), &t
	}
	c.Atrasada = c.Em != nil && s.Now().Sub(*c.Em) > copiaAtrasada
	return c
}

// ---------- repetir o que falhou ----------

// RepetirRodada pede ao GitHub para rodar de novo as partes que falharam. Só nos repositórios de teste configurados e com o token
// próprio de repetição; o pedido fica na auditoria antes de sair.
func (s *Service) RepetirRodada(ctx context.Context, dono, nome string, rodada int64, in GitHubRepetirEntrada) error {
	d, err := s.Dono(ctx)
	if err != nil {
		return err
	}
	repo := ""
	for _, r := range s.cfg.GitHubCIRepos {
		if strings.EqualFold(r, dono+"/"+nome) {
			repo = r
		}
	}
	if repo == "" {
		return naoEncontrado()
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return err
	}
	if s.cfg.GitHubCIToken == "" {
		return apperr.Conflict("A repetição de rodadas não está configurada. Falta NITROUS_GITHUB_CI_TOKEN no servidor.")
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return s.auditarTx(ctx, tx, d, Acao{Nome: "github.repetir_falha", AlvoTipo: "rodada", AlvoNome: repo + " nº " + strconv.FormatInt(rodada, 10), Motivo: motivo})
	}); err != nil {
		return err
	}
	m := s.memoriaDoGitHub()
	err = m.repetir.RepetirFalhas(ctx, repo, rodada)
	m.repo(repo).expirar()
	var limite *github.ErroLimite
	switch {
	case err == nil:
		return nil
	case errors.Is(err, github.ErrNaoEncontrado):
		return apperr.NotFound("Rodada")
	case errors.As(err, &limite):
		return apperr.TooManyRequests("O GitHub atingiu o limite de uso. Tente novamente mais tarde.", max(limite.Ate.Sub(s.Now()), time.Second))
	}
	slog.WarnContext(ctx, "console: repetir rodada no GitHub", "err", err)
	return apperr.Conflict("O GitHub não aceitou a repetição. Confira no GitHub a situação da rodada e a permissão do token.")
}
