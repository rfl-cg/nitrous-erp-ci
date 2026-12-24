package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarPerfilIA(api huma.API) {
	op := func(id, metodo, caminho string) huma.Operation {
		return huma.Operation{OperationID: id, Method: metodo, Path: caminho, Summary: "Perfil de IA: rascunho e publicação", Tags: []string{"Configurações"}, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, acaoAdministrarGrupo)}
	}
	huma.Register(api, op("ler-perfil-ia", http.MethodGet, "/acesso/ia"), func(ctx context.Context, in *SujeitoPerfilIA) (*struct{ Body EditorPerfilIA }, error) {
		o, e := s.EditarPerfilIA(ctx, *in, nil)
		return &struct{ Body EditorPerfilIA }{o}, httpapi.Err(ctx, e)
	})
	huma.Register(api, op("rascunho-perfil-ia", http.MethodPut, "/acesso/ia"), func(ctx context.Context, in *struct {
		SujeitoPerfilIA
		Body RascunhoPerfilIA
	}) (*struct{ Body EditorPerfilIA }, error) {
		o, e := s.EditarPerfilIA(ctx, in.SujeitoPerfilIA, &in.Body)
		return &struct{ Body EditorPerfilIA }{o}, httpapi.Err(ctx, e)
	})
	huma.Register(api, op("publicar-perfil-ia", http.MethodPost, "/acesso/ia/publicar"), func(ctx context.Context, in *struct {
		SujeitoPerfilIA
		Body PublicarPerfilIAInput
	}) (*struct{ Body EditorPerfilIA }, error) {
		o, e := s.PublicarPerfilIA(ctx, in.SujeitoPerfilIA, in.Body.Versao)
		return &struct{ Body EditorPerfilIA }{o}, httpapi.Err(ctx, e)
	})
}
