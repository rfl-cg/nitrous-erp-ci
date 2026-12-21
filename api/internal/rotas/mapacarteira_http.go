package rotas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// registrarMapaCarteira expõe o mapa da carteira (CRM-G06). Mesmo service; sem ferramenta MCP, porque a resposta traz coordenadas (regra do LX-05).
func (s *Service) registrarMapaCarteira(api huma.API) {
	sec := httpapi.Bearer
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: CRM de campo"}, Security: sec}
	}
	huma.Register(api, op("mapa-carteira-campo", http.MethodGet, "/crm-campo/mapa-carteira", "Mapa da carteira: clientes por situação, prospecções abertas e buracos de cobertura"),
		func(ctx context.Context, in *FiltroMapaCarteira) (*httpapi.Corpo[MapaCarteira], error) {
			r, err := s.MapaCarteira(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	agendar := op("agendar-mapa-carteira-campo", http.MethodPost, "/crm-campo/mapa-carteira/agendar", "Agendar em lote os clientes escolhidos no mapa na rota de um dia")
	agendar.Metadata = acesso.Declarar(agendar.Metadata, PermVisitar+"|"+PermEditar) // a mesma que AgendarDoMapa exige antes de validar a data
	huma.Register(api, agendar,
		func(ctx context.Context, in *httpapi.Corpo[AgendarMapaInput]) (*httpapi.Corpo[AgendarMapaSaida], error) {
			r, err := s.AgendarDoMapa(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
}
