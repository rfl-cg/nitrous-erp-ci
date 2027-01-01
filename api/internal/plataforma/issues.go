package plataforma

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
)

// AbridorDeIssue é o que as outras telas do console usam para pedir uma issue no GitHub. A origem e a chave identificam o motivo
// (ex.: «sentry» e o código do problema): o mesmo par abre uma issue só.
type AbridorDeIssue interface {
	AbrirIssue(ctx context.Context, origem, chave, titulo, corpo string, etiquetas []string) (numero int, err error)
}

var _ AbridorDeIssue = (*Service)(nil)

// ErrIssuesNaoConfigurado: a abertura de issues ainda não está disponível.
var ErrIssuesNaoConfigurado = apperr.Conflict("A abertura de issues ainda não está disponível neste console.")

// AbrirIssue ainda não abre nada: responde «não configurado».
func (s *Service) AbrirIssue(context.Context, string, string, string, string, []string) (int, error) {
	return 0, ErrIssuesNaoConfigurado
}

// registrarIssues expõe as rotas das issues do GitHub (usar opDono).
func (s *Service) registrarIssues(huma.API) {}
