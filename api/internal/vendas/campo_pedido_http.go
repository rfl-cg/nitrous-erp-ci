package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarCampoPedido(api huma.API) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: Campo"}, Security: httpapi.Bearer}
	}
	huma.Register(api, op("regras-campo", http.MethodGet, "/campo/regras", "Limites do vendedor no pedido de campo (teto de desconto)"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[RegrasCampo], error) {
			resultado, err := s.RegrasCampo(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	// POST sem gravação: continua na somente leitura (de emergência ou do plano), senão o pedido guardado no aparelho não é conferido
	huma.Register(api, httpapi.SemGuardaPlano(op("conferir-pedido-campo", http.MethodPost, "/campo/conferir", "Conferir o pedido de campo com as regras do servidor, sem gravar")),
		func(ctx context.Context, in *struct {
			Etapa string `query:"etapa" enum:"orcamento,venda" doc:"Formulário do computador: verifica como «Salvar» salvaria este documento. Vazio: o envio do app de campo"`
			Body  PedidoInput
		}) (*httpapi.Corpo[ConferenciaCampo], error) {
			conferir := s.ConferirCampo
			if in.Etapa != "" {
				conferir = func(ctx context.Context, corpo PedidoInput) (ConferenciaCampo, error) {
					return s.ConferirFormulario(ctx, in.Etapa, corpo)
				}
			}
			resultado, err := conferir(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
}
