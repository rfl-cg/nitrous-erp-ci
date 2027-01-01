package melhoria

import "nitrous/api/internal/platform/github"

// O cliente do GitHub é da plataforma (platform/github); aqui ficam os nomes que a melhoria já usa.
type (
	ClienteGitHub = github.Cliente
	IssueGH       = github.Issue
	ComentarioGH  = github.Comentario
)

// ErrIssueNaoEncontrada: o GitHub respondeu 404 (issue inexistente ou de outro repositório).
var ErrIssueNaoEncontrada = github.ErrIssueNaoEncontrada
