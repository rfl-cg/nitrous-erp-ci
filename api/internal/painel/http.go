package painel

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type PainelCatalogo struct {
	Widgets []PainelWidgetInfo `json:"widgets"`
}

type bodyLayout struct{ Body PainelLayout }

func (s *Service) Register(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Painel"}
	reg := func(id, method, path, resumo string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: tag, Security: sec, DefaultStatus: status}
	}
	huma.Register(api, reg("listar-painel-layouts", http.MethodGet, "/painel/layouts", "Layouts salvos do usuário", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PainelLayoutLista }, error) {
			r, err := s.ListarLayouts(ctx)
			return &struct{ Body PainelLayoutLista }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("criar-painel-layout", http.MethodPost, "/painel/layouts", "Salvar um layout novo (até 20 por usuário)", 201),
		func(ctx context.Context, in *struct{ Body PainelLayoutEntrada }) (*bodyLayout, error) {
			r, err := s.CriarLayout(ctx, in.Body)
			return &bodyLayout{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("atualizar-painel-layout", http.MethodPut, "/painel/layouts/{id}", "Regravar um layout do usuário", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PainelLayoutEntrada
		}) (*bodyLayout, error) {
			r, err := s.AtualizarLayout(ctx, uuid.MustParse(in.ID), in.Body)
			return &bodyLayout{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("excluir-painel-layout", http.MethodDelete, "/painel/layouts/{id}", "Excluir um layout do usuário", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return &struct{}{}, httpapi.Err(ctx, s.ExcluirLayout(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg("definir-painel-layout-padrao", http.MethodPost, "/painel/layouts/{id}/padrao", "Marcar o layout como o de entrada", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*bodyLayout, error) {
			r, err := s.DefinirPadrao(ctx, uuid.MustParse(in.ID), true)
			return &bodyLayout{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("remover-painel-layout-padrao", http.MethodDelete, "/painel/layouts/{id}/padrao", "Desmarcar o layout de entrada (volta ao modelo do perfil)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*bodyLayout, error) {
			r, err := s.DefinirPadrao(ctx, uuid.MustParse(in.ID), false)
			return &bodyLayout{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("catalogo-painel", http.MethodGet, "/painel/catalogo", "Catálogo de widgets, com os bloqueados e a permissão que falta", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PainelCatalogo }, error) {
			l, err := s.Catalogo(ctx)
			return &struct{ Body PainelCatalogo }{PainelCatalogo{Widgets: l}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("modelos-painel", http.MethodGet, "/painel/modelos", "Modelos de layout por perfil", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PainelModelos }, error) {
			r, err := s.Modelos(ctx)
			return &struct{ Body PainelModelos }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("inicial-painel", http.MethodGet, "/painel/inicial", "Layout inicial do painel: o padrão do usuário ou o modelo do perfil", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PainelInicial }, error) {
			r, err := s.Inicial(ctx)
			return &struct{ Body PainelInicial }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("implantacao-painel", http.MethodGet, "/painel/implantacao", "Checklist de implantação da empresa", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PainelImplantacao }, error) {
			r, err := s.Implantacao(ctx)
			return &struct{ Body PainelImplantacao }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("revisar-passo-implantacao", http.MethodPost, "/painel/implantacao/{passo}/revisar", "Marcar como revisado um passo do checklist que já vem pronto", 0),
		func(ctx context.Context, in *struct {
			Passo string `path:"passo" enum:"plano_contas,formas_pagamento"`
		}) (*struct{ Body PainelImplantacao }, error) {
			r, err := s.RevisarPasso(ctx, in.Passo)
			return &struct{ Body PainelImplantacao }{r}, httpapi.Err(ctx, err)
		})
	op := reg("dados-painel", http.MethodPost, "/painel/dados", "Dados dos widgets (sem efeito colateral)", 0)
	op.Description = "Calcula os widgets pedidos de uma vez. Cada widget volta com status ok, proibido ou erro: a falha de um não afeta os outros. Idempotente e sem efeito colateral (é um POST apenas por causa da lista de widgets)."
	huma.Register(api, op,
		func(ctx context.Context, in *struct{ Body PainelDadosEntrada }) (*struct{ Body map[string]PainelResultado }, error) {
			r, err := s.Dados(ctx, in.Body)
			return &struct{ Body map[string]PainelResultado }{r}, httpapi.Err(ctx, err)
		})
}
