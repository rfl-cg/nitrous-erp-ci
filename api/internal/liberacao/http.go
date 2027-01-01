package liberacao

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
)

// Register expõe as rotas do dono em /v1/plataforma/liberacoes*. Sem ferramenta MCP, como o resto do console.
func (s *Service) Register(api huma.API) {
	huma.Register(api, plataforma.OpDono("plataforma-liberacoes-observacoes", http.MethodGet, "/liberacoes/observacoes",
		"SAAS-02: uso de serviços que as empresas não têm (só observação; nada é bloqueado)"),
		func(ctx context.Context, in *struct {
			Empresa string `query:"empresa" format:"uuid"`
			Servico string `query:"servico"`
			Canal   string `query:"canal" enum:"http,mcp,job,"`
			De      string `query:"de" format:"date"`
			Ate     string `query:"ate" format:"date"`
			Pagina  int    `query:"pagina" default:"1" minimum:"1"`
			PorPag  int    `query:"por_pagina" default:"25" minimum:"1" maximum:"200"`
		}) (*struct{ Body ObservacaoLiberacaoPagina }, error) {
			f := FiltroObservacoes{Servico: in.Servico, Canal: in.Canal, Pagina: in.Pagina, PorPag: in.PorPag}
			f.Empresa, _ = uuid.Parse(in.Empresa)
			campos := apperr.Fields{}
			dia := func(campo, valor string) *time.Time {
				if valor == "" { // filtro não informado
					return nil
				}
				d, ok := br.ParseData(campos, campo, valor)
				if !ok {
					return nil
				}
				return &d
			}
			f.De, f.Ate = dia("de", in.De), dia("ate", in.Ate)
			if err := campos.Err(); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			p, err := s.Observacoes(ctx, f)
			return &struct{ Body ObservacaoLiberacaoPagina }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, plataforma.OpDono("plataforma-liberacoes", http.MethodGet, "/liberacoes", "SAAS-02: serviços liberados por empresa"),
		func(ctx context.Context, in *struct {
			Empresa   string `query:"empresa" format:"uuid"`
			Servico   string `query:"servico"`
			Origem    string `query:"origem" enum:"adicional,manual,cupom,"`
			Retiradas bool   `query:"retiradas" doc:"Inclui as liberações já retiradas"`
			Pagina    int    `query:"pagina" default:"1" minimum:"1"`
			PorPag    int    `query:"por_pagina" default:"25" minimum:"1" maximum:"200"`
		}) (*struct{ Body LiberacaoServicoPagina }, error) {
			f := FiltroLiberacoes{Servico: in.Servico, Origem: in.Origem, Retiradas: in.Retiradas, Pagina: in.Pagina, PorPag: in.PorPag}
			f.Empresa, _ = uuid.Parse(in.Empresa)
			p, err := s.Liberacoes(ctx, f)
			return &struct{ Body LiberacaoServicoPagina }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, plataforma.OpDono("plataforma-liberacao-conceder", http.MethodPost, "/liberacoes",
		"SAAS-02: liberar um serviço para uma empresa (com motivo; vai para a auditoria)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body ConcederLiberacaoEntrada }) (*struct{ Body LiberacaoServico }, error) {
			x, err := s.Conceder(ctx, in.Body)
			return &struct{ Body LiberacaoServico }{x}, httpapi.Err(ctx, err)
		})
	huma.Register(api, plataforma.OpDono("plataforma-liberacao-retirar", http.MethodPost, "/liberacoes/{id}/retirar",
		"SAAS-02: retirar uma liberação (com motivo; vai para a auditoria)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RetirarLiberacaoEntrada
		}) (*struct{ Body LiberacaoServico }, error) {
			x, err := s.Retirar(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body LiberacaoServico }{x}, httpapi.Err(ctx, err)
		})
}
