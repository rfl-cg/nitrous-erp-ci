package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarRecuperacaoCodigo(api huma.API) {
	tag := []string{"Autenticação"}
	huma.Register(api, huma.Operation{OperationID: "esqueci-senha-codigo", Method: http.MethodPost, Path: "/auth/senha/esqueci-codigo", Summary: "Solicitar o código (WhatsApp ou e-mail) para redefinir a senha", Tags: tag,
		Description: "Responde sempre igual, exista a conta ou não, tenha ela celular verificado ou não. O código vale por 10 minutos."},
		func(ctx context.Context, in *struct{ Body EsqueciSenhaCodigoInput }) (*struct{ Body EsqueciSenhaOut }, error) {
			o, err := s.EsqueciSenhaCodigo(ctx, in.Body)
			return &struct{ Body EsqueciSenhaOut }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "redefinir-senha-codigo", Method: http.MethodPost, Path: "/auth/senha/redefinir-codigo", Summary: "Redefinir a senha com o código recebido", Tags: tag, DefaultStatus: 204,
		Description: "Derruba todas as sessões da pessoa. Código errado, vencido ou de conta inexistente respondem igual."},
		func(ctx context.Context, in *struct{ Body RedefinirSenhaCodigoInput }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RedefinirSenhaCodigo(ctx, in.Body))
		})
}
