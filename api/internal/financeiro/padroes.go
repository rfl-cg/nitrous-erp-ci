package financeiro

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PadroesDePagar devolve a conta do plano (pelo código de fábrica, ex.: 1.2.1 «Comissão de vendedores»), a forma de pagamento e a conta
// bancária que um módulo usa para criar uma conta a pagar pelo caminho comum (CriarEmTx) sem pedir isso à pessoa: a primeira forma ativa
// de pagamento e a conta da forma (ou a primeira da loja), a mesma escolha que a sincronização de documentos já faz.
func PadroesDePagar(ctx context.Context, tx pgx.Tx, loja uuid.UUID, planoCodigo string) (plano, forma, conta uuid.UUID, err error) {
	if plano, err = planoPadrao(ctx, tx, planoCodigo); err != nil {
		return
	}
	f, err := formaDaParcela(ctx, tx, Pagar, ParcelaOrigem{})
	if err != nil {
		return
	}
	conta, err = contaDaForma(ctx, tx, f, loja)
	return plano, f.id, conta, err
}
