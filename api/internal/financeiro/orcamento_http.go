package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarOrcamento expõe o orçamento de despesas (FIN-08); o MCP chama os mesmos métodos do service.
func (s *Service) registrarOrcamento(api huma.API) {
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Financeiro: Orçamento de despesas"}, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, reg("listar-orcamento-despesas", http.MethodGet, "/financeiro/orcamento-despesas", "Orçamentos de despesa do ano (orçado e realizado por categoria e mês)", 0),
		func(ctx context.Context, in *FiltroOrcamentoDespesa) (*httpapi.Corpo[OrcamentoDespesaLista], error) {
			resultado, err := s.ListarOrcamentoDespesas(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("verificar-orcamento-despesas", http.MethodGet, "/financeiro/orcamento-despesas/verificar", "O que uma conta a pagar faria com o orçamento da categoria no mês (faixa «já gasto X de Y»)", 0),
		func(ctx context.Context, in *FiltroOrcamentoVerificar) (*httpapi.Corpo[OrcamentoVerificacao], error) {
			resultado, err := s.VerificarOrcamento(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("salvar-orcamento-despesas", http.MethodPut, "/financeiro/orcamento-despesas", "Definir o orçamento de uma categoria no ano (cria ou substitui o da mesma loja, ano e categoria)", 0),
		func(ctx context.Context, in *httpapi.Corpo[OrcamentoDespesaInput]) (*httpapi.Corpo[OrcamentoDespesa], error) {
			resultado, err := s.SalvarOrcamentoDespesa(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("excluir-orcamento-despesas", http.MethodDelete, "/financeiro/orcamento-despesas/{id}", "Excluir o orçamento de uma categoria", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirOrcamentoDespesa(ctx, uuid.MustParse(in.ID)))
		})
}
