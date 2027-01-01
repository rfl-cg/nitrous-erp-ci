package itens

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

// registrarReajuste liga as rotas do reajuste de preços em massa (PRC-01). A regra fica em reajuste.go; o MCP chama os mesmos métodos.
func (s *Service) registrarReajuste(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Itens: Reajuste de preços"}
	huma.Register(api, huma.Operation{OperationID: "previa-reajuste-precos", Method: http.MethodPost, Path: "/reajustes-preco/previa",
		Summary: "Prévia do reajuste de preços: linha a linha, sem gravar (PRC-01)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct{ Body PreviaReajusteInput }) (*struct{ Body PreviaReajuste }, error) {
			r, err := s.PreviaReajuste(ctx, in.Body)
			return &struct{ Body PreviaReajuste }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "exportar-previa-reajuste-precos", Method: http.MethodPost, Path: "/reajustes-preco/previa/exportar",
		Summary: "Exportar a prévia do reajuste (xlsx ou csv)", Tags: tag, Security: sec}),
		func(ctx context.Context, in *struct {
			Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
			Body    PreviaReajusteInput
		}) (*httpapi.FileOutput, error) {
			b, nome, err := s.ExportarPreviaReajuste(ctx, in.Body, in.Formato)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			mime := xlsxMime
			if in.Formato == "csv" {
				mime = "text/csv; charset=utf-8"
			}
			return arquivo(b, nome, mime), nil
		})
	huma.Register(api, idempotencia.Marcar(huma.Operation{OperationID: "aplicar-reajuste-precos", Method: http.MethodPost, Path: "/reajustes-preco", DefaultStatus: 201,
		Summary: "Aplicar o reajuste de preços (grava pela ficha de cada produto; item editado no meio é pulado)", Tags: tag, Security: sec}),
		func(ctx context.Context, in *struct{ Body AplicarReajusteInput }) (*struct{ Body ResultadoReajuste }, error) {
			r, err := s.AplicarReajuste(ctx, in.Body)
			return &struct{ Body ResultadoReajuste }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-reajustes-preco", Method: http.MethodGet, Path: "/reajustes-preco",
		Summary: "Histórico dos reajustes de preços", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			Page    int `query:"page" default:"1" minimum:"1"`
			PerPage int `query:"per_page" default:"25" minimum:"1" maximum:"200"`
		}) (*httpapi.PageOutput[ReajusteResumo], error) {
			l, total, err := s.ListarReajustes(ctx, in.Page, in.PerPage)
			return &httpapi.PageOutput[ReajusteResumo]{Body: httpapi.Page[ReajusteResumo]{Items: l, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-reajuste-preco", Method: http.MethodGet, Path: "/reajustes-preco/{id}",
		Summary: "Um reajuste de preços: o que mudou em cada produto", Tags: tag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body ReajusteDetalhe }, error) {
			r, err := s.ObterReajuste(ctx, uuid.MustParse(in.ID))
			return &struct{ Body ReajusteDetalhe }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "desfazer-reajuste-preco", Method: http.MethodPost, Path: "/reajustes-preco/{id}/desfazer",
		Summary: "Desfazer o reajuste: restaura os valores anteriores apenas dos produtos não editados depois (permitido uma única vez)", Tags: tag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body ResultadoDesfazer }, error) {
			r, err := s.DesfazerReajuste(ctx, uuid.MustParse(in.ID))
			return &struct{ Body ResultadoDesfazer }{r}, httpapi.Err(ctx, err)
		})
}
