package numeracao

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) Register(api huma.API) {
	reg := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Configurações: Numerações"}, Security: httpapi.Bearer}
	}
	huma.Register(api, reg("obter-numeracoes", http.MethodGet, "/config/numeracoes", "Numerações de cadastros, vendas, estoque e financeiro, com o modo de compartilhamento"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[NumeracaoGeral], error) {
			resultado, err := s.Obter(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("salvar-numeracoes", http.MethodPut, "/config/numeracoes", "Definir o último número usado de cada registro"),
		func(ctx context.Context, in *httpapi.Corpo[NumeracaoGeralEntrada]) (*httpapi.Corpo[NumeracaoGeral], error) {
			resultado, err := s.Salvar(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("definir-modo-numeracao", http.MethodPut, "/config/numeracoes/modo", "Escolher como as lojas compartilham a numeração (só antes do primeiro documento numerado)"),
		func(ctx context.Context, in *httpapi.Corpo[NumeracaoModoEntrada]) (*httpapi.Corpo[NumeracaoGeral], error) {
			resultado, err := s.DefinirModo(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
}
