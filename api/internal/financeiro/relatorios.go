package financeiro

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// Peças do Financeiro que os relatórios (pacote relatorios) reaproveitam, para não refazer a conta de total e saldo
// do lançamento nem o saldo anterior das contas bancárias.

// TotalSQL é o valor do lançamento com juros e desconto (alias l = lancamentos).
const TotalSQL = totalSQL

// SaldoSQL é o que ainda falta quitar do lançamento (alias l = lancamentos).
const SaldoSQL = saldoSQL

// EfeitoBaixaSQL é o efeito da baixa no caixa, com sinal: positivo no receber, negativo no pagar (aliases l = lancamentos, b = lancamento_baixas).
const EfeitoBaixaSQL = efeitoBaixaSQL

// PagoComCreditoSQL é a parte do valor pago do lançamento (alias l) que veio de crédito do cliente: não é dinheiro novo (OE-29b).
const PagoComCreditoSQL = pagoComCreditoSQL

// SaldoAnteriorContas é o saldo inicial das contas bancárias ativas mais o efeito das baixas anteriores a ini.
// lojas nil = todas as lojas; conta uuid.Nil = todas as contas.
func SaldoAnteriorContas(ctx context.Context, tx pgx.Tx, ini time.Time, lojas []uuid.UUID, conta uuid.UUID) (decimal.Decimal, error) {
	return saldoAnterior(ctx, tx, ini, lojas, conta)
}
