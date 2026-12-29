package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// Rotas do «visto em» do link do orçamento e da venda (a regra fica em proposta_visto.go).
func (s *Service) registrarVisto(api huma.API, sec []map[string][]string) {
	huma.Register(api, huma.Operation{OperationID: "abertura-pedido", Method: http.MethodPost, Path: "/publico/pedidos/{token}/abertura", Summary: "Sinal de que uma pessoa abriu o link do orçamento (idempotente por sessão; sem login)", Tags: []string{"Vendas: link público"}, DefaultStatus: 204, MaxBodyBytes: 512},
		func(ctx context.Context, in *AberturaReq) (*struct{}, error) {
			if _, err := s.RegistrarAbertura(ctx, in.Token, in); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct{}{}, nil
		})
	for _, etapa := range []string{Orcamento, Venda} {
		etapa := etapa
		base := map[string]string{Orcamento: "/orcamentos", Venda: "/vendas"}[etapa]
		op := func(id, method, path, summary string) huma.Operation {
			return huma.Operation{OperationID: id + "-" + etapa, Method: method, Path: base + path, Summary: summary, Tags: []string{map[string]string{Orcamento: "Vendas: Orçamentos", Venda: "Vendas: Vendas"}[etapa]}, Security: sec}
		}
		huma.Register(api, op("visto-link", http.MethodGet, "/{id}/visto", "Quando o cliente abriu o link (primeira, última e quantas sessões)"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[VistoLink], error) {
				v, err := s.Visto(ctx, etapa, uuid.MustParse(in.ID))
				return httpapi.Ok(ctx, v, err)
			})
		huma.Register(api, op("rastreio-link", http.MethodPut, "/{id}/visto/rastreio", "Ativar ou desativar o rastreio de aberturas do link"),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body VistoEntrada
			}) (*httpapi.Corpo[VistoLink], error) {
				v, err := s.DefinirRastreio(ctx, etapa, uuid.MustParse(in.ID), in.Body.NaoRastrear)
				return httpapi.Ok(ctx, v, err)
			})
	}
}
