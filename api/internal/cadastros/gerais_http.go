package cadastros

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registerGerais(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "obter-config-gerais", Method: "GET", Path: "/configuracoes/gerais", Summary: "Consultar configurações gerais", Tags: []string{"Configurações"}, Security: httpapi.Bearer}, func(ctx context.Context, _ *struct{}) (*struct{ Body ConfigGerais }, error) {
		v, e := s.ObterConfigGerais(ctx)
		return &struct{ Body ConfigGerais }{v}, httpapi.Err(ctx, e)
	})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-gerais", Method: "PUT", Path: "/configuracoes/gerais", Summary: "Salvar configurações gerais", Tags: []string{"Configurações"}, Security: httpapi.Bearer}, func(ctx context.Context, in *struct{ Body ConfigGerais }) (*struct{ Body ConfigGerais }, error) {
		v, e := s.SalvarConfigGerais(ctx, in.Body)
		return &struct{ Body ConfigGerais }{v}, httpapi.Err(ctx, e)
	})
}
