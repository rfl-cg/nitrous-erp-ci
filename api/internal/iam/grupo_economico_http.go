package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarGrupoEconomico expõe o grupo econômico (EMP-02). Todas as rotas exigem sessão de pessoa; a gestão exige administrador.
func (s *Service) registrarGrupoEconomico(api huma.API, out func(Tokens, string) *tokensOut) {
	tag := []string{"Grupo econômico"}
	huma.Register(api, huma.Operation{OperationID: "listar-empresas-do-grupo", Method: http.MethodGet, Path: "/auth/empresas", Summary: "Empresas do grupo econômico da pessoa", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EmpresasGrupoOut }, error) {
			o, err := s.EmpresasDoGrupo(ctx)
			return &struct{ Body EmpresasGrupoOut }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "trocar-empresa", Method: http.MethodPost, Path: "/auth/trocar-empresa", Summary: "Trocar de empresa do grupo", Description: "Abre a sessão da mesma pessoa em outra empresa do grupo, sem novo login. Revoga o refresh token da empresa de origem.", Tags: tag, Security: httpapi.Bearer, Metadata: somenteLeituraOK()}),
		func(ctx context.Context, in *struct {
			ModoParam
			Body TrocarEmpresaInput
		}) (*tokensOut, error) {
			t, err := s.TrocarEmpresa(ctx, in.Body.TenantID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return out(t, in.Modo), nil
		})
	huma.Register(api, huma.Operation{OperationID: "gestao-grupo-economico", Method: http.MethodGet, Path: "/grupo-economico", Summary: "Gestão do grupo econômico (administrador)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body VisaoGrupo }, error) {
			v, err := s.VisaoDoGrupo(ctx)
			return &struct{ Body VisaoGrupo }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "criar-empresa-no-grupo", Method: http.MethodPost, Path: "/grupo-economico/empresas", Summary: "Criar outra empresa no grupo", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body CriarEmpresaGrupoInput }) (*struct{ Body EmpresaGrupo }, error) {
			e, err := s.CriarEmpresaNoGrupo(ctx, in.Body)
			return &struct{ Body EmpresaGrupo }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "convidar-para-grupo", Method: http.MethodPost, Path: "/grupo-economico/convites", Summary: "Convidar outra empresa para o grupo", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body ConviteGrupoInput }) (*struct{ Body ConviteGrupoOut }, error) {
			c, err := s.ConvidarParaGrupo(ctx, in.Body)
			return &struct{ Body ConviteGrupoOut }{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "aceitar-convite-de-grupo", Method: http.MethodPost, Path: "/grupo-economico/convites/aceitar", Summary: "Aceitar o convite de outra empresa", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body AceitarConviteGrupoInput }) (*struct{ Body EmpresaGrupo }, error) {
			e, err := s.AceitarConviteGrupo(ctx, in.Body)
			return &struct{ Body EmpresaGrupo }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "revogar-vinculo-de-grupo", Method: http.MethodPost, Path: "/grupo-economico/vinculos/{id}/revogar", Summary: "Revogar o acesso de um membro do grupo a esta empresa", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204}),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RevogarVinculoGrupo(ctx, uuid.MustParse(in.ID)))
		})
}
