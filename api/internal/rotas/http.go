package rotas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

func (s *Service) Register(api huma.API) {
	sec := httpapi.Bearer
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: Rotas de visita"}, Security: sec, DefaultStatus: status}
	}
	huma.Register(api, op("ler-config-rotas-visita", http.MethodGet, "/rotas-visita/config", "Raio do check-in, precisão do GPS, checklist e mapa das rotas de visita", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ConfigRotasVisita], error) {
			r, err := s.LerConfig(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("salvar-config-rotas-visita", http.MethodPut, "/rotas-visita/config", "Salvar o raio do check-in, a precisão do GPS e o checklist", 0),
		func(ctx context.Context, in *httpapi.Corpo[ConfigRotasVisitaInput]) (*httpapi.Corpo[ConfigRotasVisita], error) {
			r, err := s.SalvarConfig(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("listar-rotas-visita", http.MethodGet, "/rotas-visita", "Listar as rotas de visita do período, com o cumprimento de cada uma", 0),
		func(ctx context.Context, in *FiltroRotas) (*httpapi.ListaOut[[]RotaVisitaResumo], error) {
			return httpapi.ComTeto(ctx, func(ctx context.Context) ([]RotaVisitaResumo, error) { return s.ListarRotas(ctx, *in) })
		})
	huma.Register(api, op("criar-rota-visita", http.MethodPost, "/rotas-visita", "Montar a rota de visita de um vendedor para um dia (opcionalmente repetida toda semana)", http.StatusCreated),
		func(ctx context.Context, in *httpapi.Corpo[RotaVisitaInput]) (*httpapi.Corpo[RotaCriada], error) {
			r, err := s.CriarRota(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("sugerir-ordem-rota-visita", http.MethodPost, "/rotas-visita/sugerir-ordem", "Sugerir a melhor ordem de visita (OSRM; sem ele, sempre pelo ponto mais próximo)", 0),
		func(ctx context.Context, in *httpapi.Corpo[SugerirOrdemInput]) (*httpapi.Corpo[OrdemSugerida], error) {
			r, err := s.SugerirOrdem(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("clientes-para-rota-visita", http.MethodGet, "/rotas-visita/clientes", "Clientes da carteira de um vendedor para montar a rota, com filtros", 0),
		func(ctx context.Context, in *FiltroClientesRota) (*httpapi.Corpo[PaginaClientesRota], error) {
			r, err := s.ClientesParaRota(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("geocodificar-clientes-rota-visita", http.MethodPost, "/rotas-visita/ancoras/geocodificar", "Localizar no mapa o endereço dos clientes (Nominatim, com cache)", 0),
		func(ctx context.Context, in *httpapi.Corpo[GeocodificarInput]) (*httpapi.Corpo[GeocodificarSaida], error) {
			r, err := s.GeocodificarClientes(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("salvar-ancora-cliente", http.MethodPut, "/rotas-visita/ancoras/{cliente_id}", "Marcar manualmente o ponto do cliente no mapa (e o raio próprio dele)", 0),
		func(ctx context.Context, in *struct {
			ClienteID uuid.UUID `path:"cliente_id"`
			Body      AncoraInput
		}) (*httpapi.Corpo[AncoraCliente], error) {
			r, err := s.SalvarAncora(ctx, in.ClienteID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("remover-ancora-cliente", http.MethodDelete, "/rotas-visita/ancoras/{cliente_id}", "Remover o ponto do cliente do mapa", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			ClienteID uuid.UUID `path:"cliente_id"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverAncora(ctx, in.ClienteID))
		})
	huma.Register(api, op("listar-visitas-rotas", http.MethodGet, "/rotas-visita/visitas", "Listar as visitas contestadas (ou decididas) do período", 0),
		func(ctx context.Context, in *FiltroContestadas) (*httpapi.ListaOut[[]VisitaRegistro], error) {
			return httpapi.ComTeto(ctx, func(ctx context.Context) ([]VisitaRegistro, error) { return s.ListarVisitas(ctx, *in) })
		})
	huma.Register(api, op("julgar-visita-rota", http.MethodPost, "/rotas-visita/visitas/{id}/julgar", "Aceitar ou manter contestada uma visita", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body JulgarInput
		}) (*httpapi.Corpo[VisitaRegistro], error) {
			r, err := s.JulgarVisita(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("foto-visita-rota", http.MethodGet, "/rotas-visita/visitas/{id}/foto", "Foto da fachada tirada no check-in", 0),
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*httpapi.ArquivoOut, error) {
			b, err := s.FotoDaVisita(ctx, in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.Imagem("image/jpeg", b, httpapi.CacheNunca), nil
		})
	huma.Register(api, op("obter-rota-visita", http.MethodGet, "/rotas-visita/{id}", "Ver uma rota de visita com as paradas, as visitas e o cumprimento", 0),
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*httpapi.ListaOut[RotaVisita], error) {
			return httpapi.ComTeto(ctx, func(ctx context.Context) (RotaVisita, error) { return s.ObterRota(ctx, in.ID) })
		})
	huma.Register(api, op("editar-rota-visita", http.MethodPut, "/rotas-visita/{id}", "Alterar o nome e os clientes (na ordem) de uma rota", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body RotaVisitaEdicao
		}) (*httpapi.Corpo[RotaVisita], error) {
			r, err := s.EditarRota(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("cancelar-rota-visita", http.MethodDelete, "/rotas-visita/{id}", "Cancelar uma rota (as visitas realizadas permanecem no histórico)", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.CancelarRota(ctx, in.ID))
		})

	s.registrarCRM(api)
	s.registrarCRM2(api)
	s.registrarCRM3(api)
	s.registrarLinhaTempo(api)
	s.registrarMapaCarteira(api)
	s.registrarCadencias(api)

	// Modo vendedor: a rota baixada de manhã e o check-in (idempotente: o aparelho reenvia até dar certo)
	campo := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: Campo"}, Security: sec}
	}
	huma.Register(api, campo("rota-do-campo", http.MethodGet, "/campo/rota", "A rota de hoje (e dos próximos dias) do vendedor, para armazenamento no aparelho"),
		func(ctx context.Context, in *struct {
			Data string `query:"data" doc:"AAAA-MM-DD. Padrão: hoje"`
			Dias int    `query:"dias" default:"1" minimum:"1" maximum:"14"`
		}) (*httpapi.ListaOut[RotaCampo], error) {
			return httpapi.ComTeto(ctx, func(ctx context.Context) (RotaCampo, error) { return s.RotaDoCampo(ctx, in.Data, in.Dias) })
		})
	huma.Register(api, idempotencia.Marcar(campo("registrar-visita-campo", http.MethodPost, "/campo/visitas", "Registrar o check-in e o resultado de uma visita (idempotente)")),
		func(ctx context.Context, in *httpapi.Corpo[VisitaInput]) (*httpapi.Corpo[VisitaRegistro], error) {
			r, err := s.RegistrarVisita(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
}
