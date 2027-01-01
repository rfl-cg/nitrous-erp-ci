package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarEsqueciSenha(api huma.API) {
	tag := []string{"Autenticação"}
	huma.Register(api, huma.Operation{OperationID: "esqueci-senha", Method: http.MethodPost, Path: "/auth/senha/esqueci", Summary: "Solicitar o link para redefinir a senha", Tags: tag,
		Description: "A resposta é sempre a mesma, exista o e-mail ou não. O link enviado vale por 1 hora e só pode ser usado uma vez."},
		func(ctx context.Context, in *struct{ Body EsqueciSenhaInput }) (*struct{ Body EsqueciSenhaOut }, error) {
			o, err := s.EsqueciSenha(ctx, in.Body)
			return &struct{ Body EsqueciSenhaOut }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "redefinir-senha", Method: http.MethodPost, Path: "/auth/senha/redefinir", Summary: "Redefinir a senha com o link recebido por e-mail", Tags: tag, DefaultStatus: 204,
		Description: "Derruba todas as sessões do usuário. Depois, entre com a senha nova."},
		func(ctx context.Context, in *struct{ Body RedefinirSenhaInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RedefinirSenha(ctx, in.Body))
		})
}
