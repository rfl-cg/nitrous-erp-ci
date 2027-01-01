package melhoria

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// O que a tela «Issues do GitHub» (CD-47, em plataforma) usa do mesmo cache e do mesmo cliente da tela «Melhorias». Nada aqui confere
// quem pede: quem chama é o service da plataforma, que já conferiu o dono.

// ErrSemToken: o token das issues não foi configurado no servidor.
var ErrSemToken = errors.New("token das issues não configurado")

// Configurado diz se há token para falar com o GitHub.
func (c *Console) Configurado() bool { return c != nil && c.gh != nil }

// Repo é o repositório das issues (dono/nome).
func (c *Console) Repo() string {
	if c == nil {
		return ""
	}
	return c.repo
}

// listarTodas lê a lista e, quando o cliente sabe dizer, se ela parou no teto.
func (c *Console) listarTodas(ctx context.Context) ([]IssueGH, bool, error) {
	if t, ok := c.gh.(interface {
		ListarIssuesTeto(context.Context) ([]IssueGH, bool, error)
	}); ok {
		return t.ListarIssuesTeto(ctx)
	}
	l, err := c.gh.ListarIssues(ctx)
	return l, false, err
}

// Instantaneo é a lista em cache (60 s). ok = false: o GitHub não respondeu e a lista é a última lida (nil se nunca houve leitura).
func (c *Console) Instantaneo(ctx context.Context) (lista []IssueGH, truncada bool, em time.Time, ok bool) {
	if !c.Configurado() {
		return nil, false, time.Time{}, false
	}
	lista, em, ok = c.issues(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(lista), c.cortada, em, ok
}

func (c *Console) esquecerLista() {
	c.mu.Lock()
	c.velha = true // a próxima leitura já traz a issue nova
	c.mu.Unlock()
}

// ProcurarLinha lê o GitHub agora (sem cache) e devolve o número da issue cujo texto tem exatamente essa linha; 0 = nenhuma. É como a
// abertura descobre que uma tentativa anterior criou a issue mas não soube o número.
func (c *Console) ProcurarLinha(ctx context.Context, linha string) (int, error) {
	if !c.Configurado() {
		return 0, ErrSemToken
	}
	lista, _, err := c.listarTodas(ctx)
	if err != nil {
		return 0, err
	}
	for _, i := range lista {
		for l := range strings.SplitSeq(i.Corpo, "\n") {
			if strings.TrimRight(l, "\r") == linha {
				return i.Numero, nil
			}
		}
	}
	return 0, nil
}

// CriarIssue cria a issue (o texto já vem limpo de quem chama) e descarta o cache da lista.
func (c *Console) CriarIssue(ctx context.Context, titulo, corpo string, etiquetas []string) (int, error) {
	if !c.Configurado() {
		return 0, ErrSemToken
	}
	n, err := c.gh.CriarIssue(ctx, titulo, corpo, etiquetas)
	c.esquecerLista() // também na falha: o GitHub pode ter criado antes de a resposta se perder
	return n, err
}
