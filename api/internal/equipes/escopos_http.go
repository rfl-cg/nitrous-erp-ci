package equipes

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// registrarEscopos põe as rotas do alcance por grupo (a coluna «Alcance» do editor de grupos, PERM-06).
func (s *Service) registrarEscopos(api huma.API, tag []string) {
	gerir := func(op huma.Operation) huma.Operation {
		op.Metadata = acesso.Declarar(op.Metadata, permEscopos)
		return op
	}
	huma.Register(api, gerir(huma.Operation{OperationID: "catalogo-escopos", Method: http.MethodGet, Path: "/acesso/escopos", Summary: "Domínios que aceitam alcance (escopo de registro), com os níveis e o padrão de hoje", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []EscopoDominioInfo }, error) {
			out, err := s.EscoposCatalogo(ctx)
			return &struct{ Body []EscopoDominioInfo }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, gerir(huma.Operation{OperationID: "obter-escopos-grupo", Method: http.MethodGet, Path: "/grupos-acesso/{id}/escopos", Summary: "Regras de alcance (escopo de registro) do grupo", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body EscoposGrupo }, error) {
			out, err := s.EscoposDoGrupo(ctx, uuid.MustParse(in.ID))
			return &struct{ Body EscoposGrupo }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, gerir(huma.Operation{OperationID: "salvar-escopos-grupo", Method: http.MethodPut, Path: "/grupos-acesso/{id}/escopos", Summary: "Alterar as regras de alcance do grupo (o que for omitido retorna ao padrão atual)", Tags: tag, Security: httpapi.Bearer}),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EscoposGrupoInput
		}) (*struct{ Body EscoposGrupo }, error) {
			out, err := s.SalvarEscoposDoGrupo(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body EscoposGrupo }{out}, httpapi.Err(ctx, err)
		})
}
