package plataforma

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/melhoria"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/texto"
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

var etiquetaDoTipo = map[string]string{"erro": "bug", "funcao": "enhancement", "atualizacao": "dependencies"}

// NovaIssue é a abertura pela tela: confere o dono e o motivo e grava na auditoria junto com o número.
func (s *Service) NovaIssue(ctx context.Context, in IssueNova) (IssueCriada, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IssueCriada{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	titulo := texto.Espacos(in.Titulo)
	if len([]rune(titulo)) < 3 {
		f.Add("titulo", "Informe um título com pelo menos 3 caracteres.")
	}
	etiqueta, ok := etiquetaDoTipo[in.Tipo]
	if !ok {
		f.Add("tipo", "Selecione o tipo.")
	}
	if in.Pedido == uuid.Nil {
		f.Add("pedido", "Identificação do pedido ausente.")
	}
	if err := f.Err(); err != nil {
		return IssueCriada{}, err
	}
	etiquetas := []string{etiqueta}
	if in.Prioridade != "" {
		etiquetas = append(etiquetas, "prioridade:"+in.Prioridade)
	}
	corpo := strings.TrimSpace(in.Descricao)
	if corpo == "" {
		corpo = "(sem descrição)"
	}
	corpo += "\n\n---\nAberta pela tela «Issues do GitHub» do console do dono."
	numero, err := s.abrirIssue(ctx, pedidoDeIssue{origem: "console", chave: in.Pedido.String(), titulo: titulo, corpo: corpo, etiquetas: etiquetas,
		aoSalvar: func(tx pgx.Tx, n int) error {
			return s.auditarTx(ctx, tx, d, Acao{Nome: "issue.abrir", AlvoTipo: "issue", AlvoNome: "nº " + strconv.Itoa(n), Motivo: motivo,
				Dados: map[string]any{"numero": n, "titulo": melhoria.Sanitizar(titulo), "etiquetas": etiquetas}})
		}})
	if err != nil {
		return IssueCriada{}, err
	}
	return IssueCriada{Numero: numero, URL: "https://github.com/" + s.gh.console.Repo() + "/issues/" + strconv.Itoa(numero)}, nil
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
