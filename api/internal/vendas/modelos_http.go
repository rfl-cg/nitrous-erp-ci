package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type filtroModelos struct {
	Etapa string `query:"etapa" enum:"orcamento,venda," doc:"Vazio = as duas"`
	Todas bool   `query:"todas" doc:"Cadastro: inclui os modelos restritos a outras lojas (exige vendas.auxiliares.ver)"`
}

// registrarModelos publica o cadastro de modelos de pedido (MOD-01) e a montagem das linhas.
func (s *Service) registrarModelos(api huma.API) {
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: Modelos de pedido"}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, op("listar-modelos-pedido", http.MethodGet, "/modelos-pedido", "Modelos de orçamento e de venda", 0),
		func(ctx context.Context, in *filtroModelos) (*httpapi.Corpo[[]ModeloPedido], error) {
			r, err := s.ListarModelos(ctx, in.Etapa, in.Todas)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("ver-modelo-pedido", http.MethodGet, "/modelos-pedido/{id}", "Modelo de pedido", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ModeloPedido], error) {
			r, err := s.ObterModelo(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("montar-pedido-de-modelo", http.MethodGet, "/modelos-pedido/{id}/montar", "Linhas do modelo com o preço e o saldo de agora (não grava o pedido)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[PedidoDeModelo], error) {
			r, err := s.MontarPedidoDeModelo(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("criar-modelo-pedido", http.MethodPost, "/modelos-pedido", "Criar modelo de pedido", 201),
		func(ctx context.Context, in *httpapi.Corpo[ModeloPedidoInput]) (*httpapi.Corpo[ModeloPedido], error) {
			r, err := s.SalvarModelo(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("atualizar-modelo-pedido", http.MethodPut, "/modelos-pedido/{id}", "Atualizar modelo de pedido", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ModeloPedidoInput
		}) (*httpapi.Corpo[ModeloPedido], error) {
			r, err := s.SalvarModelo(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("excluir-modelo-pedido", http.MethodDelete, "/modelos-pedido/{id}", "Excluir modelo de pedido", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirModelo(ctx, uuid.MustParse(in.ID)))
		})
}
