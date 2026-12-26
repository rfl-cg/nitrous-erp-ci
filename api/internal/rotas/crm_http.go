package rotas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

// registrarCRM expõe o CRM de campo (fase 1). Mesmo service do MCP; nenhuma regra aqui.
func (s *Service) registrarCRM(api huma.API) {
	sec := httpapi.Bearer
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: CRM de campo"}, Security: sec, DefaultStatus: status}
	}
	huma.Register(api, op("listar-frequencias-visita", http.MethodGet, "/crm-campo/frequencias", "Clientes da carteira com a frequência de visita (e a sugerida pelo histórico de compras)", 0),
		func(ctx context.Context, in *FiltroFrequencias) (*httpapi.Corpo[PaginaFrequencias], error) {
			r, err := s.ListarFrequencias(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("definir-frequencia-visita", http.MethodPut, "/crm-campo/clientes/{cliente_id}/frequencia", "Definir a frequência de visita de um cliente (semanal, quinzenal ou mensal)", 0),
		func(ctx context.Context, in *struct {
			ClienteID uuid.UUID `path:"cliente_id"`
			Body      FrequenciaInput
		}) (*httpapi.Corpo[FrequenciaCliente], error) {
			r, err := s.DefinirFrequencia(ctx, in.ClienteID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("remover-frequencia-visita", http.MethodDelete, "/crm-campo/clientes/{cliente_id}/frequencia", "Retirar o cliente do roteiro automático", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			ClienteID uuid.UUID `path:"cliente_id"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverFrequencia(ctx, in.ClienteID))
		})
	huma.Register(api, op("aplicar-sugestoes-frequencia-visita", http.MethodPost, "/crm-campo/frequencias/aplicar-sugestoes", "Atribuir a frequência sugerida aos clientes da carteira sem frequência definida", 0),
		func(ctx context.Context, in *httpapi.Corpo[AplicarSugestoesInput]) (*httpapi.Corpo[AplicarSugestoesSaida], error) {
			r, err := s.AplicarSugestoes(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("roteiro-semana-visita", http.MethodGet, "/crm-campo/roteiro", "O roteiro da semana: visitas por dia, atrasadas, ordem e distâncias", 0),
		func(ctx context.Context, in *FiltroRoteiro) (*httpapi.Corpo[RoteiroSemana], error) {
			r, err := s.Roteiro(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("gerar-roteiro-semana-visita", http.MethodPost, "/crm-campo/roteiro/gerar", "Gerar as visitas da semana pela frequência dos clientes e reagendar as atrasadas para hoje (idempotente)", 0),
		func(ctx context.Context, in *httpapi.Corpo[GerarRoteiroInput]) (*httpapi.Corpo[GerarRoteiroSaida], error) {
			r, err := s.GerarRoteiro(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("sugestoes-visita", http.MethodGet, "/crm-campo/roteiro/sugestoes", "Clientes sugeridos pela frequência (ou encontrados na busca) para «Adicionar visita»", 0),
		func(ctx context.Context, in *FiltroSugestoes) (*httpapi.Corpo[[]SugestaoVisita], error) {
			r, err := s.SugestoesVisita(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("adicionar-visita-roteiro", http.MethodPost, "/crm-campo/roteiro/adicionar", "Incluir uma visita num dia, na melhor posição ou no fim", 0),
		func(ctx context.Context, in *httpapi.Corpo[AdicionarVisitaInput]) (*httpapi.Corpo[DiaRoteiro], error) {
			r, err := s.AdicionarVisita(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("reordenar-rota-visita", http.MethodPut, "/crm-campo/roteiro/{rota_id}/ordem", "Alterar a ordem das visitas do dia (arrastar ou setas)", 0),
		func(ctx context.Context, in *struct {
			RotaID uuid.UUID `path:"rota_id"`
			Body   OrdemRotaInput
		}) (*httpapi.Corpo[DiaRoteiro], error) {
			r, err := s.ReordenarRota(ctx, in.RotaID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("otimizar-rota-visita", http.MethodPost, "/crm-campo/roteiro/{rota_id}/otimizar", "Ordenar as visitas pendentes pela melhor rota no mapa", 0),
		func(ctx context.Context, in *struct {
			RotaID uuid.UUID `path:"rota_id"`
		}) (*httpapi.Corpo[DiaRoteiro], error) {
			r, err := s.OtimizarRota(ctx, in.RotaID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("cliente-360", http.MethodGet, "/crm-campo/clientes/{cliente_id}/360", "O cliente antes da visita: alertas, títulos vencidos, crédito, itens que costuma comprar e não incluiu,  últimas compras e última visita", 0),
		func(ctx context.Context, in *struct {
			ClienteID uuid.UUID `path:"cliente_id"`
		}) (*httpapi.Corpo[Cliente360], error) {
			r, err := s.Cliente360(ctx, in.ClienteID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, idempotencia.Marcar(op("checkout-visita-campo", http.MethodPost, "/campo/visitas/{id}/checkout", "Fazer o check-out da visita: resultado, nota, pedido e duração (idempotente)", 0)),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body CheckoutInput
		}) (*httpapi.Corpo[VisitaRegistro], error) {
			r, err := s.Checkout(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("positivacao-cobertura", http.MethodGet, "/crm-campo/positivacao", "Positivação e cobertura da carteira por vendedor no período", 0),
		func(ctx context.Context, in *FiltroPositivacao) (*httpapi.Corpo[ResumoPositivacao], error) {
			r, err := s.Positivacao(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("clientes-nao-cobertos", http.MethodGet, "/crm-campo/positivacao/clientes", "Clientes da carteira sem visita e sem compra no período (ou acima dos limites de dias)", 0),
		func(ctx context.Context, in *FiltroNaoCobertos) (*httpapi.Corpo[PaginaNaoCobertos], error) {
			r, err := s.ClientesNaoCobertos(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
}
