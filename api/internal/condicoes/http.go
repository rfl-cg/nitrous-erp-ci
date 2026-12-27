package condicoes

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// Register põe as condições de pagamento na API (Financeiro › Opções auxiliares). O MCP chama os mesmos métodos do Service.
func (s *Service) Register(api huma.API) {
	tag := []string{"Financeiro: Condições de pagamento"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tag, Security: httpapi.Bearer}
	}
	huma.Register(api, op("listar-condicoes-pagamento", http.MethodGet, "/financeiro/condicoes-pagamento", "Listar as condições de pagamento (a padrão primeiro)"),
		func(ctx context.Context, in *struct {
			Busca  string `query:"busca" required:"false" doc:"Parte do nome"`
			Ativas bool   `query:"ativas" required:"false" doc:"Só as ativas (as que se pode escolher numa venda, compra ou lançamento)"`
		}) (*httpapi.Corpo[[]CondicaoPagamento], error) {
			resultado, err := s.Listar(ctx, in.Busca, in.Ativas)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("simular-condicao-pagamento", http.MethodPost, "/financeiro/condicoes-pagamento/simulacao", "Simular as parcelas de uma condição (salva ou rascunho) para um total e uma emissão; não grava nada"),
		func(ctx context.Context, in *httpapi.Corpo[SimulacaoCondicaoEntrada]) (*httpapi.Corpo[SimulacaoCondicao], error) {
			resultado, err := s.Simular(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("sugerir-desconto-antecipacao", http.MethodGet, "/financeiro/condicoes-pagamento/contas/{id}/desconto", "Sugerir o desconto por antecipação de baixar uma conta (a pagar ou a receber) numa data"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Data  string `query:"data" required:"false" doc:"AAAA-MM-DD. Vazio = hoje"`
			Valor string `query:"valor" required:"false" doc:"Quanto da conta será pago. Vazio = o saldo"`
		}) (*httpapi.Corpo[DescontoAntecipacao], error) {
			resultado, err := s.Desconto(ctx, uuid.MustParse(in.ID), in.Data, in.Valor)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("ver-condicao-pagamento", http.MethodGet, "/financeiro/condicoes-pagamento/{id}", "Ver uma condição de pagamento"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CondicaoPagamento], error) {
			resultado, err := s.Obter(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("criar-condicao-pagamento", http.MethodPost, "/financeiro/condicoes-pagamento", "Criar uma condição de pagamento"),
		func(ctx context.Context, in *httpapi.Corpo[CondicaoEntrada]) (*httpapi.Corpo[CondicaoPagamento], error) {
			resultado, err := s.Criar(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("atualizar-condicao-pagamento", http.MethodPut, "/financeiro/condicoes-pagamento/{id}", "Editar, inativar ou tornar padrão uma condição de pagamento"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CondicaoEntrada
		}) (*httpapi.Corpo[CondicaoPagamento], error) {
			resultado, err := s.Atualizar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("duplicar-condicao-pagamento", http.MethodPost, "/financeiro/condicoes-pagamento/{id}/duplicar", "Duplicar uma condição de pagamento"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CondicaoPagamento], error) {
			resultado, err := s.Duplicar(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
}
