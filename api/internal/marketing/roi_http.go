package marketing

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

func (s *Service) registrarROI(api huma.API) {
	const base = "/marketing/campanhas-roi"
	huma.Register(api, operacao("listar-campanhas-roi", http.MethodGet, base, "Listar campanhas de marketing"),
		func(ctx context.Context, in *FiltroCampanhasROI) (*httpapi.Corpo[httpapi.Page[CampanhaROIResumo]], error) {
			out, err := s.CampanhasROI(ctx, *in, false)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("selecionar-campanha-roi", http.MethodGet, base+"/opcoes", "Listar campanhas ativas para pedidos"),
		func(ctx context.Context, in *FiltroCampanhasROI) (*httpapi.Corpo[httpapi.Page[CampanhaROIResumo]], error) {
			out, err := s.CampanhasROI(ctx, *in, true)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("ver-campanha-roi", http.MethodGet, base+"/{id}", "Consultar campanha e custos"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CampanhaROIDetalhe], error) {
			out, err := s.CampanhaROI(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, idempotencia.Marcar(operacao("criar-campanha-roi", http.MethodPost, base, "Cadastrar campanha de marketing")),
		func(ctx context.Context, in *struct{ Body CampanhaROIInput }) (*httpapi.Corpo[CampanhaROIDetalhe], error) {
			out, err := s.SalvarCampanhaROI(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("atualizar-campanha-roi", http.MethodPut, base+"/{id}", "Editar campanha de marketing"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CampanhaROIInput
		}) (*httpapi.Corpo[CampanhaROIDetalhe], error) {
			out, err := s.SalvarCampanhaROI(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("relatorio-roi", http.MethodGet, "/relatorios/roi", "Consultar retorno sobre investimento"),
		func(ctx context.Context, in *FiltroRelatorioROI) (*httpapi.Corpo[httpapi.Page[LinhaRelatorioROI]], error) {
			out, err := s.RelatorioROI(ctx, *in)
			return httpapi.Ok(ctx, out, err)
		})
}
