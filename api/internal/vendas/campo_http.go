package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarCampo(api huma.API) {
	sec := httpapi.Bearer
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: Campo"}, Security: sec}
	}
	huma.Register(api, op("catalogo-campo", http.MethodGet, "/campo/catalogo", "Catálogo para vender em campo (grupos, fotos, preços e estoque da loja; delta para o cache offline)"),
		func(ctx context.Context, in *FiltroCampo) (*httpapi.Corpo[CatalogoCampo], error) {
			resultado, err := s.ObterCatalogoCampo(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("obter-config-campo", http.MethodGet, "/campo/config", "Visibilidade do estoque no catálogo do vendedor"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ConfigCampo], error) {
			resultado, err := s.ObterConfigCampo(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("salvar-config-campo", http.MethodPut, "/campo/config", "Salvar a visibilidade do estoque no catálogo do vendedor"),
		func(ctx context.Context, in *struct {
			Body struct {
				ConfigCampo
				edicao.Precondicao
			}
		}) (*httpapi.Corpo[ConfigCampo], error) {
			resultado, err := s.SalvarConfigCampo(ctx, in.Body.ConfigCampo, in.Body.Versao)
			return httpapi.Ok(ctx, resultado, err)
		})
}
