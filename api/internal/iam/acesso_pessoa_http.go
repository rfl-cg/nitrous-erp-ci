package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// listaPessoasOut é a lista de sempre (vetor) mais o total no cabeçalho.
type listaPessoasOut struct {
	Total int `header:"X-Total-Count" doc:"Total de pessoas que casam com a busca"`
	Body  []AcessoPessoaResumo
}

// registrarAcessoPessoas expõe o acesso por pessoa (PERM-22): grupos adicionais, ajustes individuais e a visão efetiva. Tudo exige
// config.grupos, declarado em cada rota para o motor e para a varredura de rotas.
func (s *Service) registrarAcessoPessoas(api huma.API) {
	tag := []string{"Configurações"}
	meta := acesso.Declarar(nil, acaoAdministrarGrupo)
	huma.Register(api, huma.Operation{OperationID: "listar-acesso-pessoas", Method: http.MethodGet, Path: "/acesso/pessoas", Summary: "Pessoas com o resumo do acesso (grupos adicionais e ajustes)", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Busca `q` por nome, e-mail ou grupo; `sort` = nome, email ou grupo. Com `per_page` vem uma página; sem ele, todas. O cabeçalho X-Total-Count informa quantas correspondem à busca."},
		func(ctx context.Context, in *httpapi.ListParams) (*listaPessoasOut, error) {
			l, total, err := s.ListarAcessoPessoas(ctx, *in)
			return &listaPessoasOut{total, l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-acesso-pessoa", Method: http.MethodGet, Path: "/acesso/pessoas/{id}", Summary: "Grupos adicionais e ajustes de uma pessoa", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body AcessoPessoa }, error) {
			p, err := s.ObterAcessoPessoa(ctx, uuid.MustParse(in.ID))
			return &struct{ Body AcessoPessoa }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-acesso-efetivo-pessoa", Method: http.MethodGet, Path: "/acesso/pessoas/{id}/efetivo", Summary: "Visão efetiva: cada ação com o que vale, o que as camadas dão e a origem", Tags: tag, Security: httpapi.Bearer, Metadata: meta},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body AcessoEfetivo }, error) {
			e, err := s.EfetivoPessoa(ctx, uuid.MustParse(in.ID))
			return &struct{ Body AcessoEfetivo }{e}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-acesso-grupos-pessoa", Method: http.MethodPut, Path: "/acesso/pessoas/{id}/grupos", Summary: "Alterar os grupos adicionais de um usuário", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Substitui a lista (vazia = nenhum). Ninguém altera o próprio acesso (403 acesso_proprio) e a empresa nunca fica sem quem administre os grupos (409 politica_tranca_empresa)."},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AcessoGruposInput
		}) (*struct{ Body AcessoPessoa }, error) {
			p, err := s.SalvarGruposPessoa(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body AcessoPessoa }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-acesso-ajustes-pessoa", Method: http.MethodPut, Path: "/acesso/pessoas/{id}/ajustes", Summary: "Alterar os ajustes individuais (ativar ou desativar) de um usuário", Tags: tag, Security: httpapi.Bearer, Metadata: meta,
		Description: "Substitui a lista (vazia = tudo herda). Cada ajuste leva o motivo. Ativar exige ter a ação; o ajuste não desfaz a negação de um grupo de restrição."},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AcessoAjustesInput
		}) (*struct{ Body AcessoPessoa }, error) {
			p, err := s.SalvarAjustesPessoa(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body AcessoPessoa }{p}, httpapi.Err(ctx, err)
		})
}
