package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// registrarErrosExtra expõe as rotas de detalhes de erros e desempenho.
func (s *Service) registrarErrosExtra(api huma.API) {
	huma.Register(api, opDono("plataforma-erros-problemas", http.MethodGet, "/erros/problemas", "CD-48: problemas do Sentry por origem, com versão, empresas afetadas e issue"),
		func(ctx context.Context, in *struct {
			Origem string `query:"origem" enum:"todos,api,interface,tarefas" default:"todos"`
		}) (*struct{ Body ErrosProblemas }, error) {
			r, err := s.ErrosProblemas(ctx, in.Origem)
			return &struct{ Body ErrosProblemas }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-erros-por-dia", http.MethodGet, "/erros/por-dia", "CD-48: eventos recebidos pelo Sentry por dia, nos últimos 14 dias"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body ErrosPorDia }, error) {
			r, err := s.ErrosPorDia(ctx)
			return &struct{ Body ErrosPorDia }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-erros-problema", http.MethodGet, "/erros/problemas/{codigo}", "CD-48: detalhe de um problema do Sentry"),
		func(ctx context.Context, in *struct {
			Codigo string `path:"codigo" maxLength:"100"`
		}) (*struct{ Body ProblemaDetalhe }, error) {
			r, err := s.ErroProblema(ctx, in.Codigo)
			return &struct{ Body ProblemaDetalhe }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-erros-correcao", http.MethodPost, "/erros/problemas/{codigo}/correcao", "CD-48: pedir a correção de um problema (abre a issue no GitHub)", http.StatusCreated),
		func(ctx context.Context, in *struct {
			Codigo string `path:"codigo" maxLength:"100"`
			Body   ErroCorrecaoEntrada
		}) (*struct{ Body IssueCriada }, error) {
			r, err := s.PedirCorrecao(ctx, in.Codigo, in.Body)
			return &struct{ Body IssueCriada }{r}, httpapi.Err(ctx, err)
		})
}
