package movimento

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// EST-03: a soma do razão de uma loja e produto. É a única definição usada pelo relatório «Integridade do estoque» (em SQL de janela,
// com DeltaSQL e CorrigeSQL) e pela conferência do ajuste marcado como correção de integridade (SomaRazao).
const (
	// DeltaSQL é a variação do movimento (alias m): entrada soma, saída subtrai.
	DeltaSQL = `CASE WHEN m.tipo = 'entrada' THEN m.quantidade ELSE -m.quantidade END`
	// CorrigeSQL é a marca do movimento que corrige uma diferença; ele não entra na soma do razão (senão a diferença nunca fecharia).
	CorrigeSQL = `m.correcao_integridade`
)

// SomaRazao devolve a soma dos movimentos sem a marca de correção e quantos movimentos existem.
func SomaRazao(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID) (soma decimal.Decimal, n int, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(`+DeltaSQL+`) FILTER (WHERE NOT `+CorrigeSQL+`), 0), count(*)::int
		FROM estoque_movimentos m WHERE m.loja_id = $1 AND m.item_id = $2`, loja, item).Scan(&soma, &n)
	return
}
