package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarMinhaSenha(api huma.API) {
	type in struct {
		Cookie string `cookie:"nitrous_refresh"`
		Body   struct {
			TrocarMinhaSenhaInput
			RefreshToken string `json:"refresh_token,omitempty" required:"false" writeOnly:"true" doc:"Refresh token da sessão atual (modo token); no navegador vai no cookie"`
		}
	}
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "trocar-minha-senha", Method: http.MethodPost, Path: "/auth/minha-senha", Summary: "Alterar a própria senha", Tags: []string{"Autenticação"}, Security: httpapi.Bearer, DefaultStatus: 204,
		Metadata: map[string]any{httpapi.MetaSemGuardaLoja: true}}),
		func(ctx context.Context, i *in) (*struct{}, error) {
			rt := i.Body.RefreshToken
			if rt == "" {
				rt = i.Cookie
			}
			return nil, httpapi.Err(ctx, s.TrocarMinhaSenha(ctx, i.Body.TrocarMinhaSenhaInput, rt))
		})
}
