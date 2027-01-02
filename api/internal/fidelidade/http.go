package fidelidade

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

func (s *Service) Register(api huma.API) {
	op := func(id, metodo, caminho, titulo string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: metodo, Path: caminho, Summary: titulo, Tags: []string{"Marketing: Fidelidade"}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, op("listar-fidelidade-config", http.MethodGet, "/fidelidade/config", "Regras do programa de pontos de cada loja (desativado por padrão)", 0),
		func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[[]FidelidadeConfigLoja], error) {
			v, err := s.ListarConfig(ctx)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("salvar-fidelidade-config", http.MethodPut, "/fidelidade/config/{loja_id}", "Ativar, desativar e ajustar o programa de pontos de uma loja", 0),
		func(ctx context.Context, in *struct {
			LojaID string `path:"loja_id" format:"uuid"`
			Body   FidelidadeConfigEntrada
		}) (*httpapi.Corpo[FidelidadeConfigLoja], error) {
			v, err := s.SalvarConfig(ctx, uuid.MustParse(in.LojaID), in.Body)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, op("extrato-fidelidade", http.MethodGet, "/clientes/{id}/fidelidade", "Saldo, pontos a vencer e extrato de pontos do cliente", 0),
		func(ctx context.Context, in *FiltroExtrato) (*httpapi.Corpo[FidelidadeExtrato], error) {
			v, err := s.Extrato(ctx, *in)
			return httpapi.Ok(ctx, v, err)
		})
	huma.Register(api, idempotencia.Marcar(op("resgatar-fidelidade", http.MethodPost, "/clientes/{id}/fidelidade/resgatar", "Trocar pontos por vale-compra (blocos da loja)", 201)),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body FidelidadeResgateEntrada
		}) (*httpapi.Corpo[FidelidadeResgate], error) {
			v, err := s.Resgatar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, v, err)
		})
}
