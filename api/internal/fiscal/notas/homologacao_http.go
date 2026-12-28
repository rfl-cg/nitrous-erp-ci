package notas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarHomologacao(api huma.API) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Fiscal: Homologação"}, Security: httpapi.Bearer}
	}
	huma.Register(api, op("estado-homologacao", http.MethodGet, "/fiscal/homologacao", "Último roteiro da loja atual, sem chamadas à SEFAZ"), func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[EstadoHomologacao], error) {
		resultado, err := s.ObterHomologacao(ctx)
		return httpapi.Ok(ctx, resultado, err)
	})
	huma.Register(api, op("checar-homologacao", http.MethodPost, "/fiscal/homologacao/pre-checagem", "Conferir cadastro/A1/CSC e consultar status; sem emissão"), func(ctx context.Context, in *struct {
		LojaID string `query:"loja_id" doc:"Loja a conferir; vazio: a loja atual"`
	}) (*httpapi.Corpo[ChecagemHomologacao], error) {
		resultado, err := s.ChecarHomologacao(ctx, in.LojaID)
		return httpapi.Ok(ctx, resultado, err)
	})
	huma.Register(api, op("rodar-homologacao", http.MethodPost, "/fiscal/homologacao", "Executar o roteiro automático BA, exclusivamente em tpAmb=2"), func(ctx context.Context, in *struct{ Body *RodarHomologacaoInput }) (*httpapi.Corpo[RoteiroHomologacao], error) {
		if in.Body == nil {
			in.Body = &RodarHomologacaoInput{}
		}
		resultado, err := s.RodarHomologacao(ctx, *in.Body)
		return httpapi.Ok(ctx, resultado, err)
	})
}
