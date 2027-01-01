// Package github é o cliente da API REST do GitHub usado pela plataforma: issues (criar, listar, ler) e leitura genérica com cache por
// ETag, limite de uso, paginação e repetição de rodadas (get.go). O token nunca entra em log nem em erro.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/rede"
)

// limiteGitHub é o teto da resposta da criação de issue (a legítima tem poucos KB).
const limiteGitHub = 256 << 10

// Cliente fala com a API REST. O token (fino, só o que aquele uso precisa) nunca entra em log nem em erro.
type Cliente struct {
	Token string
	Repo  string // dono/repositório
	Base  string // padrão https://api.github.com
	HTTP  *http.Client
	// PermitirLocal libera loopback e rede privada no cliente padrão (só fora da produção: servidor falso de teste/dev).
	PermitirLocal bool

	criar   sync.Once
	cliente *http.Client // o padrão, montado no primeiro uso

	mu           sync.Mutex // cache e limite da leitura genérica (get.go)
	cache        map[string]entradaCache
	cacheBytes   int // soma dos corpos guardados
	seguidas     int // recusas seguidas por limite sem prazo informado (a espera dobra)
	bloqueadoAte time.Time
}

func (c *Cliente) base() string {
	if b := strings.TrimRight(c.Base, "/"); b != "" {
		return b
	}
	return "https://api.github.com"
}

func (c *Cliente) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	c.criar.Do(func() { c.cliente = rede.Politica{PermitirLocal: c.PermitirLocal}.Cliente(20 * time.Second) })
	return c.cliente
}

// pedido monta a chamada com os cabeçalhos comuns. Sem token (leitura de repositório público) não vai Authorization.
func (c *Cliente) pedido(ctx context.Context, metodo, endereco string, corpo io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, metodo, endereco, corpo)
	if err != nil {
		return nil, errors.New("pedido inválido")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	return req, nil
}

func (c *Cliente) CriarIssue(ctx context.Context, titulo, corpo string, etiquetas []string) (int, error) {
	base := c.base()
	cli := c.http()
	c.mu.Lock()
	ate := c.bloqueadoAte
	c.mu.Unlock()
	if time.Now().Before(ate) {
		return 0, &ErroLimite{ate}
	}
	b, _ := json.Marshal(map[string]any{"title": titulo, "body": corpo, "labels": etiquetas})
	req, err := c.pedido(ctx, http.MethodPost, base+"/repos/"+c.Repo+"/issues", bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := cli.Do(req)
	if err != nil {
		return 0, errors.New("falha de rede ao falar com o GitHub") // o erro do http.Client não leva o cabeçalho, mas não arriscamos
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		if ate, ok := c.recusa(res, time.Now()); ok {
			return 0, &ErroLimite{ate}
		}
		if res.StatusCode >= 400 && res.StatusCode < 500 {
			return 0, fmt.Errorf("%w (%d)", ErrCriacaoRecusada, res.StatusCode)
		}
		return 0, fmt.Errorf("GitHub respondeu %d", res.StatusCode)
	}
	c.zerarRecusas()
	var out struct {
		Number int `json:"number"`
	}
	if rede.LerJSON(res.Body, limiteGitHub, &out) != nil || out.Number == 0 {
		return 0, errors.New("resposta inesperada do GitHub")
	}
	return out.Number, nil
}

// ErrCriacaoRecusada: o GitHub recusou a criação (4xx), então nada foi criado; rede e 5xx não dão essa certeza.
var ErrCriacaoRecusada = errors.New("o GitHub recusou a criação")

// ErrIssueNaoEncontrada: o GitHub respondeu 404 (issue inexistente ou de outro repositório).
var ErrIssueNaoEncontrada = errors.New("issue não encontrada")

// Issue é o que a tela precisa de uma issue. Só leitura.
type Issue struct {
	Numero       int
	Titulo       string
	Corpo        string
	Estado       string // open | closed
	Etiquetas    []string
	Autor        string
	URL          string
	Comentarios  int
	CriadaEm     time.Time
	AtualizadaEm time.Time
	FechadaEm    *time.Time
	MotivoEstado string // state_reason do GitHub: completed, not_planned, reopened ou vazio
}

// Comentario é um comentário de uma issue.
type Comentario struct {
	Autor    string
	Corpo    string
	CriadoEm time.Time
}

type issueJSON struct {
	Number    int        `json:"number"`
	Title     string     `json:"title"`
	Body      *string    `json:"body"`
	State     string     `json:"state"`
	HTMLURL   string     `json:"html_url"`
	Comments  int        `json:"comments"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ClosedAt  *time.Time `json:"closed_at"`
	Reason    string     `json:"state_reason"`
	User      *struct {
		Login string `json:"login"`
	} `json:"user"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	PullRequest json.RawMessage `json:"pull_request"`
}

func (j issueJSON) paraIssue() Issue {
	i := Issue{Numero: j.Number, Titulo: j.Title, Estado: j.State, URL: j.HTMLURL, Comentarios: j.Comments, CriadaEm: j.CreatedAt, AtualizadaEm: j.UpdatedAt, FechadaEm: j.ClosedAt, MotivoEstado: j.Reason, Etiquetas: []string{}}
	if j.Body != nil {
		i.Corpo = *j.Body
	}
	if j.User != nil {
		i.Autor = j.User.Login
	}
	for _, l := range j.Labels {
		i.Etiquetas = append(i.Etiquetas, l.Name)
	}
	return i
}

// maxPaginasGH limita a listagem a 300 issues (3 páginas de 100): basta para a caixa de melhorias e protege a cota da API.
const maxPaginasGH = 3

func (c *Cliente) get(ctx context.Context, caminho string, q url.Values, saida any) error {
	u := c.base() + "/repos/" + c.Repo + caminho
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	c.mu.Lock()
	ate := c.bloqueadoAte
	c.mu.Unlock()
	if time.Now().Before(ate) {
		return &ErroLimite{ate}
	}
	req, err := c.pedido(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	res, err := c.http().Do(req)
	if err != nil {
		return errors.New("falha de rede ao falar com o GitHub")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return ErrIssueNaoEncontrada
	}
	if res.StatusCode != http.StatusOK {
		if ate, ok := c.recusa(res, time.Now()); ok {
			return &ErroLimite{ate}
		}
		return fmt.Errorf("GitHub respondeu %d", res.StatusCode)
	}
	if err := rede.LerJSON(res.Body, 8<<20, saida); err != nil {
		return errors.New("resposta inesperada do GitHub")
	}
	return nil
}

// ListarIssues devolve as issues (abertas e fechadas, da mais nova para a mais antiga), sem pull requests.
func (c *Cliente) ListarIssues(ctx context.Context) ([]Issue, error) {
	out, _, err := c.ListarIssuesTeto(ctx)
	return out, err
}

// ListarIssuesTeto é o ListarIssues que também diz se a leitura parou no teto de páginas (pode haver issues mais antigas de fora).
func (c *Cliente) ListarIssuesTeto(ctx context.Context) (out []Issue, truncada bool, err error) {
	out = []Issue{}
	for pg := 1; pg <= maxPaginasGH; pg++ {
		var lote []issueJSON
		q := url.Values{"state": {"all"}, "per_page": {"100"}, "page": {strconv.Itoa(pg)}, "sort": {"created"}, "direction": {"desc"}}
		if err := c.get(ctx, "/issues", q, &lote); err != nil {
			return nil, false, err
		}
		for _, j := range lote {
			if len(j.PullRequest) > 0 && string(j.PullRequest) != "null" {
				continue
			}
			out = append(out, j.paraIssue())
		}
		if len(lote) < 100 {
			return out, false, nil
		}
	}
	return out, true, nil
}

func (c *Cliente) LerIssue(ctx context.Context, numero int) (Issue, error) {
	var j issueJSON
	if err := c.get(ctx, "/issues/"+strconv.Itoa(numero), nil, &j); err != nil {
		return Issue{}, err
	}
	if len(j.PullRequest) > 0 && string(j.PullRequest) != "null" {
		return Issue{}, ErrIssueNaoEncontrada // o GitHub responde pull request em /issues/{n}; a lista já os esconde, o detalhe também
	}
	return j.paraIssue(), nil
}

func (c *Cliente) ComentariosIssue(ctx context.Context, numero int) ([]Comentario, error) {
	var js []struct {
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"created_at"`
		User      *struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	if err := c.get(ctx, "/issues/"+strconv.Itoa(numero)+"/comments", url.Values{"per_page": {"100"}}, &js); err != nil {
		return nil, err
	}
	out := make([]Comentario, 0, len(js))
	for _, j := range js {
		cm := Comentario{Corpo: j.Body, CriadoEm: j.CreatedAt}
		if j.User != nil {
			cm.Autor = j.User.Login
		}
		out = append(out, cm)
	}
	return out, nil
}
