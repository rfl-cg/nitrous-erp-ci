package planos

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// Register expõe GET /conta/plano.
func (s *Service) Register(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "conta-plano", Method: http.MethodGet, Path: "/conta/plano", Summary: "Plano da empresa, fim do teste e limites (EMP-04)",
		Tags: []string{"Conta"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PlanoEmpresa }, error) {
			e, err := s.Estado(ctx)
			return &struct{ Body PlanoEmpresa }{e}, httpapi.Err(ctx, err)
		})
}
