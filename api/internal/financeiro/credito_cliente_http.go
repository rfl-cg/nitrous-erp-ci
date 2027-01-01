package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

// registrarCreditos expõe o crédito do cliente (OE-29b). O uso do crédito numa conta a receber é a baixa com usar_credito (rota de baixas).
func (s *Service) registrarCreditos(api huma.API, reg func(tag, id, method, path, summary string, status int) huma.Operation) {
	const tag = "Crédito do cliente"
	huma.Register(api, reg(tag, "listar-creditos-cliente", http.MethodGet, "/financeiro/creditos-cliente", "Listar adiantamentos e créditos de clientes, com o saldo de cada um e por cliente", 0),
		func(ctx context.Context, in *FiltroCreditos) (*httpapi.Corpo[PaginaCreditos], error) {
			r, err := s.ListarCreditos(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, idempotencia.Marcar(reg(tag, "registrar-adiantamento-cliente", http.MethodPost, "/financeiro/creditos-cliente", "Registrar adiantamento: o valor entra na conta bancária e gera crédito para o cliente (não é receita)", 201)),
		func(ctx context.Context, in *httpapi.Corpo[AdiantamentoClienteInput]) (*httpapi.Corpo[CreditoCliente], error) {
			r, err := s.RegistrarAdiantamento(ctx, in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "cancelar-credito-cliente", http.MethodPost, "/financeiro/creditos-cliente/{id}/cancelar", "Cancelar um crédito que ainda não foi usado (estorna o recebimento)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[CreditoCliente], error) {
			r, err := s.CancelarCredito(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, idempotencia.Marcar(reg(tag, "devolver-credito-cliente", http.MethodPost, "/financeiro/creditos-cliente/{id}/devolver", "Devolver o adiantamento ao cliente em dinheiro (saída da conta bancária; reduz o saldo do crédito)", 0)),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body DevolucaoCreditoInput
		}) (*httpapi.Corpo[CreditoCliente], error) {
			r, err := s.DevolverCredito(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "desfazer-devolucao-credito-cliente", http.MethodPost, "/financeiro/creditos-cliente/{id}/devolucoes/{devolucao_id}/desfazer", "Desfazer a devolução do adiantamento (estorna a saída; só sem conciliação e com o período aberto)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			DevolucaoID string `path:"devolucao_id" format:"uuid"`
		}) (*httpapi.Corpo[CreditoCliente], error) {
			r, err := s.DesfazerDevolucaoCredito(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.DevolucaoID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "saldo-credito-cliente", http.MethodGet, "/financeiro/clientes/{id}/credito/saldo", "Crédito disponível de um cliente para pagar contas a receber (todas as lojas, sem detalhe)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[SaldoCreditoCliente], error) {
			r, err := s.SaldoCreditoCliente(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg(tag, "extrato-credito-cliente", http.MethodGet, "/financeiro/clientes/{id}/credito", "Extrato do crédito de um cliente: entradas, usos e estornos, com o saldo", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ExtratoCredito], error) {
			r, err := s.ExtratoCreditoCliente(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
}
