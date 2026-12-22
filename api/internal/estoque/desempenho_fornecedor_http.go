package estoque

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarDesempenhoFornecedor: FOR-02, só leitura (estoque.compras.ver; o preço só vem com relatorios.custos.ver).
func (s *Service) registrarDesempenhoFornecedor(api huma.API) {
	reg := func(id, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: http.MethodGet, Path: path, Summary: summary, Tags: []string{"Estoque: Desempenho de fornecedores"}, Security: httpapi.Bearer}
	}
	huma.Register(api, reg("listar-desempenho-fornecedores", "/desempenho-fornecedores", "Nota de cada fornecedor com compra no período (6 ou 12 meses)"),
		func(ctx context.Context, in *FiltroDesempenhoLista) (*httpapi.Corpo[DesempenhoLista], error) {
			r, err := s.ListarDesempenhoFornecedores(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("obter-desempenho-fornecedor", "/desempenho-fornecedores/{id}", "Ficha de desempenho do fornecedor: prazo, entrega, preço, devoluções e nota"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			FiltroDesempenho
		}) (*httpapi.Corpo[DesempenhoFornecedor], error) {
			r, err := s.DesempenhoFornecedor(ctx, uuid.MustParse(in.ID), in.FiltroDesempenho)
			return httpapi.Ok(ctx, r, err)
		})
}
