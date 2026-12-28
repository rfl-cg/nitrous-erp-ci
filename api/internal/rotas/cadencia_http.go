package rotas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarCadencias expõe as cadências de contato (CRM-G04). Mesmo service do MCP; nenhuma regra aqui.
func (s *Service) registrarCadencias(api huma.API) {
	sec := httpapi.Bearer
	op := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Vendas: CRM de campo"}, Security: sec, DefaultStatus: status}
	}
	type idPath struct {
		ID uuid.UUID `path:"id"`
	}
	huma.Register(api, op("listar-cadencias", http.MethodGet, "/crm-campo/cadencias", "Modelos de cadência de contato, com os passos e as inscrições ativas", 0),
		func(ctx context.Context, in *FiltroCadencias) (*httpapi.Corpo[PaginaCadencias], error) {
			r, err := s.ListarCadencias(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("criar-cadencia", http.MethodPost, "/crm-campo/cadencias", "Criar um modelo de cadência (passos com dia, tipo e texto)", http.StatusCreated),
		func(ctx context.Context, in *httpapi.Corpo[CadenciaInput]) (*httpapi.Corpo[Cadencia], error) {
			r, err := s.CriarCadencia(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("listar-inscricoes-cadencia", http.MethodGet, "/crm-campo/cadencias/inscricoes", "Inscrições em cadência, com o passo pendente e se o envio da mensagem está disponível. O vendedor vê apenas as próprias", 0),
		func(ctx context.Context, in *FiltroInscricoes) (*httpapi.Corpo[PaginaInscricoes], error) {
			r, err := s.ListarInscricoes(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("inscrever-em-cadencia", http.MethodPost, "/crm-campo/cadencias/inscricoes", "Aplicar uma cadência a um cliente, prospecção ou oportunidade (repetir devolve a inscrição ativa que já existe)", http.StatusCreated),
		func(ctx context.Context, in *httpapi.Corpo[InscreverInput]) (*httpapi.Corpo[InscricaoCadencia], error) {
			r, err := s.Inscrever(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("concluir-passo-cadencia", http.MethodPost, "/crm-campo/cadencias/inscricoes/{id}/feito", "Marcar o passo pendente como concluído e seguir para o próximo", 0),
		func(ctx context.Context, in *idPath) (*httpapi.Corpo[InscricaoCadencia], error) {
			r, err := s.ConcluirPasso(ctx, in.ID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("pular-passo-cadencia", http.MethodPost, "/crm-campo/cadencias/inscricoes/{id}/pular", "Pular o passo pendente e seguir para o próximo", 0),
		func(ctx context.Context, in *idPath) (*httpapi.Corpo[InscricaoCadencia], error) {
			r, err := s.PularPasso(ctx, in.ID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("parar-cadencia", http.MethodPost, "/crm-campo/cadencias/inscricoes/{id}/parar", "Interromper a cadência (o motivo fica «manual»)", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body PararInscricaoInput
		}) (*httpapi.Corpo[InscricaoCadencia], error) {
			r, err := s.PararInscricao(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("enviar-passo-cadencia", http.MethodPost, "/crm-campo/cadencias/inscricoes/{id}/enviar", "Confirmar o envio da mensagem do passo (WhatsApp, só com consentimento do contato) e seguir para o próximo", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body EnviarPassoInput
		}) (*httpapi.Corpo[InscricaoCadencia], error) {
			r, err := s.EnviarPasso(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("ver-cadencia", http.MethodGet, "/crm-campo/cadencias/{id}", "Ver um modelo de cadência", 0),
		func(ctx context.Context, in *idPath) (*httpapi.Corpo[Cadencia], error) {
			r, err := s.VerCadencia(ctx, in.ID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("salvar-cadencia", http.MethodPut, "/crm-campo/cadencias/{id}", "Alterar nome, destino, situação e passos de um modelo de cadência", 0),
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body CadenciaInput
		}) (*httpapi.Corpo[Cadencia], error) {
			r, err := s.SalvarCadencia(ctx, in.ID, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("apagar-cadencia", http.MethodDelete, "/crm-campo/cadencias/{id}", "Excluir um modelo que nunca teve inscrição (com inscrições, desative)", http.StatusNoContent),
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ApagarCadencia(ctx, in.ID))
		})
}
