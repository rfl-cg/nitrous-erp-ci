package financeiro

import (
	"net/http"

	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

// registrarCartao expõe o cartão de crédito da empresa (FIN-04): cadastro, compras e estornos, faturas, fechar, reabrir e pagar.
func (s *Service) registrarCartao(api huma.API, reg func(tag, id, method, path, summary string, status int) huma.Operation) {
	const tag = "Cartões da empresa"
	huma.Register(api, reg(tag, "listar-cartoes-empresa", http.MethodGet, "/financeiro/cartoes", "Cartões de crédito da empresa, com limite usado e disponível", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]CartaoEmpresa], error) {
			resultado, err := s.ListarCartoes(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "criar-cartao-empresa", http.MethodPost, "/financeiro/cartoes", "Cadastrar cartão (fechamento, vencimento e limite)", 201),
		func(ctx context.Context, in *httpapi.Corpo[CartaoEmpresaInput]) (*httpapi.Corpo[CartaoEmpresa], error) {
			resultado, err := s.SalvarCartao(ctx, uuid.Nil, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "obter-cartao-empresa", http.MethodGet, "/financeiro/cartoes/{id}", "Ver cartão", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CartaoEmpresa], error) {
			resultado, err := s.ObterCartao(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "atualizar-cartao-empresa", http.MethodPut, "/financeiro/cartoes/{id}", "Atualizar cartão", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CartaoEmpresaInput
		}) (*httpapi.Corpo[CartaoEmpresa], error) {
			resultado, err := s.SalvarCartao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg(tag, "lancar-compra-cartao-empresa", http.MethodPost, "/financeiro/cartoes/{id}/itens", "Lançar compra ou estorno no cartão (à vista ou parcelado n/N nas faturas seguintes)", 201)),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body CompraCartaoInput
		}) (*httpapi.Corpo[[]FaturaCartaoItem], error) {
			resultado, err := s.LancarNoCartao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "listar-faturas-cartao", http.MethodGet, "/financeiro/cartoes/faturas", "Faturas dos cartões", 0),
		func(ctx context.Context, in *struct {
			CartaoID string `query:"cartao_id"`
			Status   string `query:"status" enum:"aberta,fechada,paga," doc:"Vazio: todas"`
		}) (*httpapi.Corpo[ListaFaturasCartao], error) {
			resultado, err := s.ListarFaturas(ctx, in.CartaoID, in.Status)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "obter-fatura-cartao", http.MethodGet, "/financeiro/cartoes/faturas/{id}", "Ver fatura com os itens", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[FaturaCartao], error) {
			resultado, err := s.ObterFatura(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "fechar-fatura-cartao", http.MethodPost, "/financeiro/cartoes/faturas/{id}/fechar", "Fechar a fatura: gera uma única conta a pagar", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[FaturaCartao], error) {
			resultado, err := s.FecharFatura(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "reabrir-fatura-cartao", http.MethodPost, "/financeiro/cartoes/faturas/{id}/reabrir", "Reabrir fatura fechada e ainda não paga", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[FaturaCartao], error) {
			resultado, err := s.ReabrirFatura(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "pagar-fatura-cartao", http.MethodPost, "/financeiro/cartoes/faturas/{id}/pagar", "Pagar a fatura inteira (baixa da conta a pagar, com alçada e período fechado)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body LancamentoBaixaInput
		}) (*httpapi.Corpo[FaturaCartao], error) {
			resultado, err := s.PagarFatura(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg(tag, "estornar-item-cartao-empresa", http.MethodPost, "/financeiro/cartoes/itens/{id}/estorno", "Estornar uma compra (limitado ao saldo da compra; na compra parcelada, cancela as parcelas futuras abertas ou distribui o estorno parcial)", 201)),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EstornoCartaoInput
		}) (*httpapi.Corpo[[]FaturaCartaoItem], error) {
			resultado, err := s.EstornarNoCartao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "editar-item-cartao-empresa", http.MethodPut, "/financeiro/cartoes/itens/{id}", "Alterar descrição, plano de contas e centro de custo de uma compra (e das parcelas); vale o fechamento do financeiro", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ItemCartaoInput
		}) (*httpapi.Corpo[FaturaCartaoItem], error) {
			resultado, err := s.EditarItemCartao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "excluir-item-cartao-empresa", http.MethodDelete, "/financeiro/cartoes/itens/{id}", "Excluir item de fatura aberta (o parcelamento é excluído integralmente)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirItemCartao(ctx, uuid.MustParse(in.ID)))
		})
}
