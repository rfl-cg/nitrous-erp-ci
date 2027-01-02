package marketing

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

func (s *Service) registrarCampanhas(api huma.API) {
	const base = "/marketing/campanhas"
	huma.Register(api, operacao("mk-listar-campanhas", http.MethodGet, base, "Listar promoções por e-mail"),
		func(ctx context.Context, in *FiltrosCampanhaMarketing) (*httpapi.Corpo[httpapi.Page[CampanhaMarketing]], error) {
			out, err := s.Campanhas(ctx, *in)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, idempotencia.Marcar(operacao("mk-criar-campanha", http.MethodPost, base, "Criar rascunho de promoção")),
		func(ctx context.Context, in *struct{ Body SalvarCampanhaMarketing }) (*httpapi.Corpo[CampanhaMarketing], error) {
			out, err := s.SalvarCampanha(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-ler-campanha", http.MethodGet, base+"/{id}", "Consultar promoção"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CampanhaMarketing], error) {
			out, err := s.Campanha(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-editar-campanha", http.MethodPut, base+"/{id}", "Salvar promoção"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body SalvarCampanhaMarketing
		}) (*httpapi.Corpo[CampanhaMarketing], error) {
			out, err := s.SalvarCampanha(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-excluir-campanha", http.MethodDelete, base+"/{id}", "Excluir rascunho de promoção"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirCampanha(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, operacao("mk-contar-publico-campanha", http.MethodPost, base+"/{id}/publico/contar", "Contar público elegível da promoção"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			httpapi.ListParams
		}) (*httpapi.Corpo[ContagemPublicoMarketing], error) {
			out, err := s.ContarPublicoCampanha(ctx, uuid.MustParse(in.ID), in.ListParams)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-agendar-campanha", http.MethodPost, base+"/{id}/enviar", "Colocar promoção na fila"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AgendarCampanhaMarketing
		}) (*httpapi.Corpo[CampanhaMarketing], error) {
			out, err := s.AgendarCampanha(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	for _, acao := range []string{"pausar", "retomar", "cancelar"} {
		huma.Register(api, operacao("mk-"+acao+"-campanha", http.MethodPost, base+"/{id}/"+acao, "Controlar envio da promoção"),
			func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CampanhaMarketing], error) {
				out, err := s.ControlarCampanha(ctx, uuid.MustParse(in.ID), acao)
				return httpapi.Ok(ctx, out, err)
			})
	}
	huma.Register(api, operacao("mk-relatorio-campanha", http.MethodGet, base+"/{id}/relatorio", "Consultar relatório da promoção"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			FiltrosRelatorioMarketing
		}) (*httpapi.Corpo[RelatorioCampanhaMarketing], error) {
			out, err := s.RelatorioCampanha(ctx, uuid.MustParse(in.ID), in.FiltrosRelatorioMarketing)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-duplicar-campanha", http.MethodPost, base+"/{id}/duplicar", "Duplicar promoção"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body DuplicarCampanhaMarketing
		}) (*httpapi.Corpo[CampanhaMarketing], error) {
			out, err := s.DuplicarCampanha(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-teste-campanha", http.MethodPost, base+"/{id}/teste", "Enviar e-mail de teste"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EnviarTesteCampanhaMarketing
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.EnviarTesteCampanha(ctx, uuid.MustParse(in.ID), in.Body))
		})
	huma.Register(api, operacao("mk-previsao-campanha", http.MethodGet, base+"/{id}/previsao", "Prever distribuição dos envios"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			FiltrosPrevisaoMarketing
		}) (*httpapi.Corpo[[]DiaPrevisaoMarketing], error) {
			out, err := s.PrevisaoCampanha(ctx, uuid.MustParse(in.ID), in.FiltrosPrevisaoMarketing)
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-resumo-campanhas", http.MethodGet, base+"/resumo", "Consultar cota e totais das promoções"),
		func(ctx context.Context, _ *struct{}) (*httpapi.Corpo[ResumoPromocoesMarketing], error) {
			out, err := s.ResumoPromocoes(ctx)
			return httpapi.Ok(ctx, out, err)
		})
}
