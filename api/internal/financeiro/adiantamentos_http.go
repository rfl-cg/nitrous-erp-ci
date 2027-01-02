package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

func (s *Service) registrarAdiantamentos(api huma.API, reg func(tag, id, method, path, summary string, status int) huma.Operation) {
	const tag = "Adiantamentos a fornecedor"
	huma.Register(api, idempotencia.Marcar(reg(tag, "criar-adiantamento-fornecedor", http.MethodPost, "/financeiro/adiantamentos", "Registrar adiantamento a fornecedor: o valor sai da conta e gera crédito para o fornecedor", 201)),
		func(ctx context.Context, in *httpapi.Corpo[AdiantamentoInput]) (*httpapi.Corpo[Adiantamento], error) {
			r, err := s.CriarAdiantamento(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "listar-adiantamentos-fornecedor", http.MethodGet, "/financeiro/adiantamentos", "Listar adiantamentos a fornecedores (com o saldo total)", 0),
		func(ctx context.Context, in *FiltroAdiantamentos) (*httpapi.Corpo[PaginaAdiantamentos], error) {
			r, err := s.ListarAdiantamentos(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "saldo-adiantamentos-fornecedor", http.MethodGet, "/financeiro/adiantamentos/saldo", "Crédito disponível de um fornecedor para abater contas a pagar", 0),
		func(ctx context.Context, in *struct {
			FornecedorID string `query:"fornecedor_id" format:"uuid"`
		}) (*httpapi.Corpo[SaldoAdiantamentoFornecedor], error) {
			id, _ := uuid.Parse(in.FornecedorID) // vazio (o campo não é obrigatório no esquema) vira erro do campo no service, depois da permissão
			r, err := s.SaldoAdiantamentos(ctx, id)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "obter-adiantamento-fornecedor", http.MethodGet, "/financeiro/adiantamentos/{id}", "Ver um adiantamento (com os abatimentos)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Adiantamento], error) {
			r, err := s.ObterAdiantamento(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "estornar-adiantamento-fornecedor", http.MethodPost, "/financeiro/adiantamentos/{id}/estornar", "Estornar o adiantamento (só se nenhum abatimento o usou)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[Adiantamento], error) {
			r, err := s.EstornarAdiantamento(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "abater-adiantamento-conta-a-pagar", http.MethodPost, "/financeiro/contas-a-pagar/{id}/abater-adiantamento", "Abater o adiantamento do fornecedor no saldo da conta a pagar (sem nova saída de dinheiro)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body AbaterAdiantamentoInput
		}) (*httpapi.Corpo[Lancamento], error) {
			r, err := s.AbaterAdiantamento(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
}
