package frete

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// FRT-02: rotas HTTP das regras de frete próprio (o service está em regras.go).

type listaRegras struct{ Body []RegraFrete }
type umaRegra struct{ Body RegraFrete }

func (s *Service) registrarRegras(api huma.API) {
	ax := []string{"Vendas: Opções auxiliares"}
	op := func(id, method, path, resumo string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: ax, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, op("listar-regras-frete", http.MethodGet, "/frete-regras", "Regras de frete próprio (entrega local)", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*listaRegras, error) {
			out, err := s.ListarRegras(ctx)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &listaRegras{out}, nil
		})
	huma.Register(api, op("criar-regra-frete", http.MethodPost, "/frete-regras", "Criar regra de frete próprio", 201),
		func(ctx context.Context, in *struct{ Body RegraFreteInput }) (*umaRegra, error) {
			out, err := s.SalvarRegra(ctx, uuid.Nil, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &umaRegra{out}, nil
		})
	huma.Register(api, op("atualizar-regra-frete", http.MethodPut, "/frete-regras/{id}", "Atualizar regra de frete próprio", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RegraFreteInput
		}) (*umaRegra, error) {
			out, err := s.SalvarRegra(ctx, uuid.MustParse(in.ID), in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &umaRegra{out}, nil
		})
	huma.Register(api, op("excluir-regra-frete", http.MethodDelete, "/frete-regras/{id}", "Excluir regra de frete próprio", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirRegra(ctx, uuid.MustParse(in.ID)))
		})
}
