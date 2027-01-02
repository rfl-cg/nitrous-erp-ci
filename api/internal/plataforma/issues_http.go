package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type IssueNova struct {
	Pedido     uuid.UUID `json:"pedido" doc:"Identifica este pedido: repetir com o mesmo valor devolve a mesma issue"`
	Tipo       string    `json:"tipo" enum:"erro,funcao,atualizacao"`
	Prioridade string    `json:"prioridade,omitempty" enum:"alta,media,baixa,"`
	Titulo     string    `json:"titulo" minLength:"3" maxLength:"120" doc:"Título da issue"`
	Descricao  string    `json:"descricao,omitempty" maxLength:"4000" doc:"Texto da issue"`
	Motivo     string    `json:"motivo" minLength:"10" maxLength:"300" doc:"Fica no registro de auditoria do console"`
}

type IssueCriada struct {
	Numero int    `json:"numero"`
	URL    string `json:"url"`
}

// registrarIssues expõe as rotas das issues do GitHub.
func (s *Service) registrarIssues(api huma.API) {
	huma.Register(api, opDono("plataforma-issues", http.MethodGet, "/issues", "CD-47: issues do GitHub com filtros, números e abertas e fechadas por dia"),
		func(ctx context.Context, in *struct {
			Q          string `query:"q" maxLength:"100" doc:"Busca no título e no texto, ou o número da issue"`
			Tipo       string `query:"tipo" enum:"erro,funcao,atualizacao,outro," required:"false"`
			Origem     string `query:"origem" enum:"sentry,ideia,revisao,verificacao,outra," required:"false"`
			Prioridade string `query:"prioridade" enum:"alta,media,baixa,sem," required:"false"`
			Situacao   string `query:"situacao" enum:"abertas,nova,em_construcao,em_producao,fechada,todas," required:"false"`
			Ordem      string `query:"ordem" enum:"prioridade,recentes," required:"false"`
			Pagina     int    `query:"pagina" default:"1" minimum:"1" maximum:"10000"`
			PorPag     int    `query:"por_pagina" default:"25" minimum:"1" maximum:"100"`
		}) (*struct{ Body IssuesPagina }, error) {
			p, err := s.Issues(ctx, IssuesFiltro{Q: in.Q, Tipo: in.Tipo, Origem: in.Origem, Prioridade: in.Prioridade, Situacao: in.Situacao, Ordem: in.Ordem, Pagina: in.Pagina, PorPag: in.PorPag})
			return &struct{ Body IssuesPagina }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-issue-abrir", http.MethodPost, "/issues", "CD-47: abrir uma issue no GitHub", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body IssueNova }) (*struct{ Body IssueCriada }, error) {
			r, err := s.NovaIssue(ctx, in.Body)
			return &struct{ Body IssueCriada }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-issues-regras", http.MethodPut, "/issues/regras", "CD-47: ativar ou desativar a abertura automática de issue para erro novo do Sentry"),
		func(ctx context.Context, in *struct{ Body IssuesRegrasEntrada }) (*struct{ Body IssuesRegras }, error) {
			r, err := s.SalvarRegrasDeIssues(ctx, in.Body)
			return &struct{ Body IssuesRegras }{r}, httpapi.Err(ctx, err)
		})
}
