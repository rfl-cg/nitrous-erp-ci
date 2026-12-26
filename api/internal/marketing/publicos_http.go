package marketing

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarPublicos(api huma.API) {
	const base = "/marketing/publicos"
	huma.Register(api, operacao("mk-listar-publicos", http.MethodGet, base, "Listar públicos salvos"),
		func(ctx context.Context, in *httpapi.ListParams) (*httpapi.PageOutput[PublicoSalvoMarketing], error) {
			out, err := s.Publicos(ctx, *in)
			return &httpapi.PageOutput[PublicoSalvoMarketing]{Body: out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, operacao("mk-salvar-publico", http.MethodPost, base, "Salvar público"),
		func(ctx context.Context, in *struct{ Body SalvarPublicoMarketing }) (*httpapi.Corpo[PublicoSalvoMarketing], error) {
			out, err := s.SalvarPublico(ctx, in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-contar-publico", http.MethodPost, base+"/contar", "Contar público e consultar amostra elegível"),
		func(ctx context.Context, in *struct {
			httpapi.ListParams
			Body CondicoesPublicoMarketing
		}) (*httpapi.Corpo[ContagemPublicoMarketing], error) {
			out, err := s.ContarPublico(ctx, in.Body, in.ListParams)
			return httpapi.Ok(ctx, out, err)
		})
}
