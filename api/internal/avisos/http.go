package avisos

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) Register(api huma.API) {
	cfg := []string{"Configurações"}
	huma.Register(api, huma.Operation{OperationID: "ler-avisos-email", Method: "GET", Path: "/config/avisos-email", Summary: "Consultar avisos por e-mail", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ConfigAvisos }, error) {
			out, err := s.Ler(ctx)
			return &struct{ Body ConfigAvisos }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-avisos-email", Method: "PUT", Path: "/config/avisos-email", Summary: "Salvar avisos por e-mail", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body EntradaAvisos }) (*struct{ Body ConfigAvisos }, error) {
			out, err := s.Salvar(ctx, in.Body)
			return &struct{ Body ConfigAvisos }{out}, httpapi.Err(ctx, err)
		})
}

// RegisterTeste só é registrado em dev e test (nunca em produção): roda os avisos da empresa na hora, para os testes de ponta a ponta.
func (s *Service) RegisterTeste(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "executar-avisos-email-teste", Method: "POST", Path: "/config/avisos-email/executar", Summary: "Executar os avisos da empresa agora (só dev/test)", Tags: []string{"Configurações"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body struct{} }, error) {
			if _, err := s.Ler(ctx); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct{ Body struct{} }{}, httpapi.Err(ctx, s.RodarEmpresa(ctx))
		})
}
