package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarGitHub expõe as rotas de GitHub (commits, rodadas de teste e cópia de segurança).
func (s *Service) registrarGitHub(api huma.API) {
	huma.Register(api, opDono("plataforma-github", http.MethodGet, "/github", "Código, rodadas de teste e cópia de segurança do GitHub"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body GitHubPainel }, error) {
			v, err := s.GitHub(ctx)
			return &struct{ Body GitHubPainel }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-github-repetir", http.MethodPost, "/github/rodadas/{dono}/{repositorio}/{id}/repetir", "Repetir as partes que falharam de uma rodada de teste (com motivo; vai para a auditoria)", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			Dono        string `path:"dono" maxLength:"100"`
			Repositorio string `path:"repositorio" maxLength:"100"`
			ID          int64  `path:"id" minimum:"1"`
			Body        GitHubRepetirEntrada
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RepetirRodada(ctx, in.Dono, in.Repositorio, in.ID, in.Body))
		})
}
