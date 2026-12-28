package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarRecompra(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "recompra-venda", Method: http.MethodPost, Path: "/vendas/{id}/recompra", Summary: "Refazer o pedido: gera um orçamento (rascunho) a partir da venda, com os preços atuais, e informa o que falta no estoque", Tags: []string{"Vendas: Vendas"}, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[RecompraResultado], error) {
			r, err := s.Recompra(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
}
