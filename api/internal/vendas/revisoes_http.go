package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
)

type revisaoIn struct {
	httpapi.IDPath
	Numero int `path:"numero" minimum:"1" doc:"Número da revisão neste orçamento"`
}

type restaurarRevisaoIn struct {
	httpapi.IDPath
	Numero int `path:"numero" minimum:"1" doc:"Número da revisão neste orçamento"`
	Body   edicao.Precondicao
}

type novaRevisaoIn struct {
	httpapi.IDPath
	Body struct {
		Motivo string `json:"motivo,omitempty" required:"false" maxLength:"300" doc:"Por que o orçamento foi revisado (ex.: cliente pediu desconto)"`
	}
}

type compararRevisoesIn struct {
	httpapi.IDPath
	De   int `query:"de" minimum:"1" doc:"Número da revisão de partida"`
	Para int `query:"para" minimum:"0" default:"0" doc:"Número da revisão de chegada; 0 = o orçamento como está agora"`
}

func (s *Service) registrarRevisoes(api huma.API) {
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Orçamentos: revisões"}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, op("listar-revisoes-orcamento", http.MethodGet, "/orcamentos/{id}/revisoes", "Histórico de revisões do orçamento (a mais nova primeiro)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]RevisaoResumo], error) {
			r, err := s.ListarRevisoes(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("criar-revisao-orcamento", http.MethodPost, "/orcamentos/{id}/revisoes", "Nova revisão: guarda o orçamento como está agora (só orçamento; venda não tem)", 201),
		func(ctx context.Context, in *novaRevisaoIn) (*httpapi.Corpo[Revisao], error) {
			r, err := s.CriarRevisao(ctx, uuid.MustParse(in.ID), in.Body.Motivo)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("comparar-revisoes-orcamento", http.MethodGet, "/orcamentos/{id}/revisoes/comparar", "Compara duas revisões (linhas adicionadas, removidas e alteradas, campos e total)", 0),
		func(ctx context.Context, in *compararRevisoesIn) (*httpapi.Corpo[Comparacao], error) {
			r, err := s.CompararRevisoes(ctx, uuid.MustParse(in.ID), in.De, in.Para)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("obter-revisao-orcamento", http.MethodGet, "/orcamentos/{id}/revisoes/{numero}", "Revisão com o retrato completo", 0),
		func(ctx context.Context, in *revisaoIn) (*httpapi.Corpo[Revisao], error) {
			r, err := s.ObterRevisao(ctx, uuid.MustParse(in.ID), in.Numero)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("restaurar-revisao-orcamento", http.MethodPost, "/orcamentos/{id}/revisoes/{numero}/restaurar", "Restaura uma revisão no orçamento e grava o resultado como revisão nova", 201),
		func(ctx context.Context, in *restaurarRevisaoIn) (*httpapi.Corpo[Revisao], error) {
			r, err := s.RestaurarRevisao(ctx, uuid.MustParse(in.ID), in.Numero, in.Body.Versao)
			return httpapi.Ok(ctx, r, err)
		})
}
