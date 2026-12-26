package flex

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) Register(api huma.API) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/vendas-flex" + path, Summary: summary, Tags: []string{"Vendas: saldo flex"}, Security: httpapi.Bearer}
	}
	huma.Register(api, op("obter-flex-config", http.MethodGet, "/config", "Configuração do saldo flex da empresa"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[FlexConfig], error) {
			v, err := s.Config(ctx)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("definir-flex-config", http.MethodPut, "/config", "Ligar o saldo flex e definir a verba (% do faturado) e o crédito por vender acima da tabela"),
		func(ctx context.Context, in *httpapi.Corpo[FlexConfig]) (*httpapi.Corpo[FlexConfig], error) {
			v, err := s.DefinirConfig(ctx, in.Body)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("saldo-flex", http.MethodGet, "/saldo", "Saldo flex do mês de quem está logado (ou de outra pessoa, com vendas.flex.ver)"),
		func(ctx context.Context, in *struct {
			FuncionarioID string `query:"funcionario_id" format:"uuid" doc:"Vazio = o seu saldo"`
		}) (*httpapi.Corpo[FlexSaldo], error) {
			v, err := s.Saldo(ctx, in.FuncionarioID)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("saldos-flex", http.MethodGet, "/saldos", "Saldo flex do mês de todos os funcionários ativos"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]FlexSaldo], error) {
			v, err := s.Saldos(ctx)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("extrato-flex", http.MethodGet, "/extrato", "FlexExtrato do saldo flex num mês: cada movimento, quem lançou e o resumo"),
		func(ctx context.Context, in *FlexExtratoFiltro) (*httpapi.Corpo[FlexExtrato], error) {
			v, err := s.Extrato(ctx, *in)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ajustar-flex", Method: http.MethodPost, Path: "/vendas-flex/ajustes", Summary: "Ajustar o saldo flex de um vendedor (com motivo, auditado)",
		Tags: []string{"Vendas: saldo flex"}, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *httpapi.Corpo[FlexAjusteInput]) (*httpapi.Corpo[FlexSaldo], error) {
			v, err := s.Ajustar(ctx, in.Body)
			return httpapi.Ok(ctx, v, err)
		})
}
