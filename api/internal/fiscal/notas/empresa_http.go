package notas

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarEmpresa(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "obter-dados-empresa", Method: "GET", Path: "/lojas/{id}/empresa", Summary: "Dados da empresa por loja", Tags: []string{"Configurações"}, Security: httpapi.Bearer}, func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[EmpresaDados], error) {
		resultado, err := s.ObterEmpresa(ctx, uuid.MustParse(in.ID))
		return httpapi.Ok(ctx, resultado, err)
	})
	huma.Register(api, huma.Operation{OperationID: "salvar-dados-empresa", Method: "PUT", Path: "/lojas/{id}/empresa", Summary: "Atualizar dados da empresa", Tags: []string{"Configurações"}, Security: httpapi.Bearer}, func(ctx context.Context, in *struct {
		httpapi.IDPath
		Body EmpresaDados
	}) (*httpapi.Corpo[EmpresaDados], error) {
		resultado, err := s.SalvarEmpresa(ctx, uuid.MustParse(in.ID), in.Body)
		return httpapi.Ok(ctx, resultado, err)
	})
}
