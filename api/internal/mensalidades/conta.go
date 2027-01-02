package mensalidades

// O lado da empresa (rotas de «Meu plano», 72B). A empresa é a da sessão. Quem confere config.empresa é o service.

import (
	"context"

	"nitrous/api/internal/platform/httpapi"
)

// Conta devolve a situação da assinatura. Não exige permissão além da sessão (como GET /conta/plano); sem config.empresa não traz fatura.
func (s *Service) Conta(context.Context) (ContaAssinatura, error) {
	return ContaAssinatura{Ligada: false, Situacao: SituacaoDesligada, Adicionais: []AdicionalAssinatura{}, Planos: []PlanoContratavel{}}, nil
}

// Faturas lista as faturas da empresa (ordena por vencimento, valor ou estado).
func (s *Service) Faturas(context.Context, httpapi.ListParams) (httpapi.Page[FaturaMensalidade], error) {
	return httpapi.Page[FaturaMensalidade]{Items: []FaturaMensalidade{}, Page: 1}, errPendente
}

// Simular calcula sem gravar.
func (s *Service) Simular(context.Context, PedidoAssinatura) (SimulacaoAssinatura, error) {
	return SimulacaoAssinatura{DeixaDeFuncionar: []string{}}, errPendente
}

// Contratar cria a assinatura e a primeira fatura (R2, R5, R7).
func (s *Service) Contratar(context.Context, PedidoAssinatura) (ContaAssinatura, error) {
	return ContaAssinatura{}, errPendente
}

// Alterar amplia na hora (com proporcional) ou agenda a redução e a troca de ciclo (R14, R15). Repetir o plano atual desfaz o agendado.
func (s *Service) Alterar(context.Context, PedidoAssinatura) (ContaAssinatura, error) {
	return ContaAssinatura{}, errPendente
}

// Cancelar vale no fim do período pago (R18).
func (s *Service) Cancelar(context.Context, CancelamentoAssinatura) (ContaAssinatura, error) {
	return ContaAssinatura{}, errPendente
}

// Retomar desfaz o cancelamento agendado.
func (s *Service) Retomar(context.Context) (ContaAssinatura, error) {
	return ContaAssinatura{}, errPendente
}
