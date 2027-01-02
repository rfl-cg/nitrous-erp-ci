package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/cupons"
	"nitrous/api/internal/platform/httpapi"
)

// ComCupons liga os cupons do Nitrous ao console.
func (s *Service) ComCupons(c *cupons.Service) *Service { s.cupons = c; return s }

type cupomSaida = struct{ Body cupons.CupomNitrous }

// registrarCupons expõe as rotas dos cupons. Sem ferramenta MCP, como o resto do console.
func (s *Service) registrarCupons(api huma.API) {
	op := opDono
	s.registrarResultadoCupons(api)
	huma.Register(api, op("plataforma-cupons", http.MethodGet, "/cupons", "SAAS-05: cupons do Nitrous"),
		func(ctx context.Context, in *struct {
			httpapi.ListParams
			Situacao string `query:"situacao" enum:"ativos,pausados,encerrados,"`
			Tipo     string `query:"tipo" enum:"percentual,valor,meses_gratis,preco_mantido,teste_ampliado,modulo_incluido,liberacao,"`
		}) (*httpapi.PageOutput[cupons.CupomNitrous], error) {
			p, err := s.ListarCupons(ctx, cupons.FiltroCupons{Busca: in.Q, Situacao: in.Situacao, Tipo: in.Tipo, Ordem: in.Sort,
				Desc: in.Order == "desc" || in.Sort == "", Pagina: in.Page, PorPagina: in.PerPage})
			return &httpapi.PageOutput[cupons.CupomNitrous]{Body: p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-cupons-resumo", http.MethodGet, "/cupons/resumo", "SAAS-05: números dos cupons"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body cupons.ResumoCuponsNitrous }, error) {
			r, err := s.ResumoCupons(ctx)
			return &struct{ Body cupons.ResumoCuponsNitrous }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-cupom-criar", http.MethodPost, "/cupons", "SAAS-05: criar cupom (com motivo; liberação sem pagamento pede o autenticador)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body cupons.CupomNitrousEntrada }) (*cupomSaida, error) {
			c, err := s.CriarCupom(ctx, in.Body)
			return &cupomSaida{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-cupom-editar", http.MethodPut, "/cupons/{id}", "SAAS-05: editar cupom (o benefício só muda antes do primeiro uso)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body cupons.CupomNitrousEntrada
		}) (*cupomSaida, error) {
			c, err := s.EditarCupom(ctx, uuid.MustParse(in.ID), in.Body)
			return &cupomSaida{c}, httpapi.Err(ctx, err)
		})
	for _, a := range []struct{ acao, resumo string }{
		{"pausar", "SAAS-05: pausar cupom"}, {"reativar", "SAAS-05: reativar cupom"}, {"encerrar", "SAAS-05: encerrar cupom (não retira benefícios)"},
	} {
		huma.Register(api, op("plataforma-cupom-"+a.acao, http.MethodPost, "/cupons/{id}/"+a.acao, a.resumo),
			func(ctx context.Context, in *struct {
				httpapi.IDPath
				Body AcaoCupomEntrada
			}) (*cupomSaida, error) {
				c, err := s.MudarEstadoCupom(ctx, uuid.MustParse(in.ID), a.acao, in.Body)
				return &cupomSaida{c}, httpapi.Err(ctx, err)
			})
	}
	huma.Register(api, op("plataforma-cupom-prorrogar", http.MethodPost, "/cupons/{id}/prorrogar", "SAAS-05: prorrogar a validade"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ProrrogarCupomEntrada
		}) (*cupomSaida, error) {
			c, err := s.ProrrogarCupom(ctx, uuid.MustParse(in.ID), in.Body)
			return &cupomSaida{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-cupom-excluir", http.MethodPost, "/cupons/{id}/excluir", "SAAS-05: excluir cupom nunca usado", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AcaoCupomEntrada
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirCupom(ctx, uuid.MustParse(in.ID), in.Body))
		})
	huma.Register(api, op("plataforma-cupom-usos", http.MethodGet, "/cupons/{id}/usos", "SAAS-05: empresas que usaram o cupom"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Page    int `query:"page" default:"1" minimum:"1"`
			PerPage int `query:"per_page" minimum:"1" maximum:"200"`
		}) (*httpapi.PageOutput[cupons.CupomNitrousUso], error) {
			p, err := s.UsosCupom(ctx, uuid.MustParse(in.ID), in.Page, in.PerPage)
			return &httpapi.PageOutput[cupons.CupomNitrousUso]{Body: p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-cupom-aplicar", http.MethodPost, "/cupons/{id}/aplicar", "SAAS-05: aplicar o cupom a uma empresa existente"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AplicarCupomEntrada
		}) (*cupomSaida, error) {
			c, err := s.AplicarCupom(ctx, uuid.MustParse(in.ID), in.Body)
			return &cupomSaida{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-cupom-retirar-beneficio", http.MethodPost, "/cupons/usos/{id}/retirar", "SAAS-05: retirar o benefício de um uso"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RetirarBeneficioEntrada
		}) (*struct{ Body BeneficioRetirado }, error) {
			r, err := s.RetirarBeneficio(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body BeneficioRetirado }{r}, httpapi.Err(ctx, err)
		})
}
