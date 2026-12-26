package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarPrimeiroAcesso(api huma.API) {
	tag := []string{"Configurações"}
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "encerrar-primeiro-acesso", Method: http.MethodPost, Path: "/primeiro-acesso/encerrar", Summary: "Concluir ou dispensar o passo a passo do primeiro acesso", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204,
		Description: "Depois disto, o assistente não é mais aberto automaticamente; é possível reabri-lo em Configurações."}),
		func(ctx context.Context, in *struct{ Body EncerrarPrimeiroAcessoInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.EncerrarPrimeiroAcesso(ctx, in.Body))
		})
	huma.Register(api, huma.Operation{OperationID: "renomear-empresa", Method: http.MethodPut, Path: "/primeiro-acesso/empresa", Summary: "Confirmar o nome da empresa", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body RenomearEmpresaInput }) (*struct{ Body RenomearEmpresaInput }, error) {
			n, err := s.RenomearEmpresa(ctx, in.Body)
			return &struct{ Body RenomearEmpresaInput }{RenomearEmpresaInput{Nome: n}}, httpapi.Err(ctx, err)
		})
}
