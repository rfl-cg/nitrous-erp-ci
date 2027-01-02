package entregas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarAcompanhamento declara as rotas do acompanhamento (ENT-05). Os caminhos literais convivem com /entregas/{id}.
func (s *Service) registrarAcompanhamento(api huma.API, reg func(id, method, path, resumo string, status int) huma.Operation) {
	huma.Register(api, reg("acompanhamento-entregas", http.MethodGet, "/entregas/acompanhamento", "Acompanhamento do dia: cargas, andamento de cada parada, chegada prevista contra a real e pontos do mapa", 0),
		func(ctx context.Context, in *FiltroAcompanhamento) (*httpapi.Corpo[Acompanhamento], error) {
			r, err := s.Acompanhamento(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("obter-avisos-entregas", http.MethodGet, "/entregas/acompanhamento/avisos", "Avisos ao cliente por WhatsApp («saiu para entrega» e «entregue»): ativados ou não e o texto", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[AvisosEntrega], error) {
			r, err := s.ObterAvisos(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("salvar-avisos-entregas", http.MethodPut, "/entregas/acompanhamento/avisos", "Ativar ou desativar os avisos ao cliente e editar o texto", 0),
		func(ctx context.Context, in *httpapi.Corpo[AvisosEntregaInput]) (*httpapi.Corpo[AvisosEntrega], error) {
			r, err := s.SalvarAvisos(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
}
