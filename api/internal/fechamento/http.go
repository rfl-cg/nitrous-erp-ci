package fechamento

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) Register(api huma.API) {
	tag := []string{"Configurações"}
	huma.Register(api, huma.Operation{OperationID: "obter-fechamento-periodo", Method: "GET", Path: "/config/fechamento", Summary: "Consultar o fechamento de período", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EstadoFechamento }, error) {
			out, err := s.Obter(ctx)
			return &struct{ Body EstadoFechamento }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "definir-fechamento-periodo", Method: "PUT", Path: "/config/fechamento", Summary: "Definir a data de fechamento de uma área", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body DefinirFechamentoInput }) (*struct{ Body EstadoFechamento }, error) {
			out, err := s.Definir(ctx, in.Body)
			return &struct{ Body EstadoFechamento }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "abrir-excecao-fechamento", Method: "POST", Path: "/config/fechamento/excecoes", Summary: "Abrir uma exceção ao fechamento de período", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body AbrirExcecaoInput }) (*struct{ Body ExcecaoFechamento }, error) {
			out, err := s.AbrirExcecao(ctx, in.Body)
			return &struct{ Body ExcecaoFechamento }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "revogar-excecao-fechamento", Method: "DELETE", Path: "/config/fechamento/excecoes/{id}", Summary: "Encerrar uma exceção ao fechamento", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RevogarExcecao(ctx, in.ID))
		})
}
