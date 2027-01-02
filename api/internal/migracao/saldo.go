package migracao

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// O saldo importado de um item numa loja é a soma das entradas da migração menos os estornos («Desfazer a importação»). Sem
// estorno, vale o mesmo que antes: existe entrada da migração = já importado.

// situacaoDoSaldo diz, para um item numa loja, se o saldo de outro sistema já está lançado e se o Nitrous já o movimentou (venda,
// ajuste, compra…). É o que impede lançar o saldo por cima.
func situacaoDoSaldo(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID) (jaMigrado, movimentado, desfeito bool, err error) {
	err = tx.QueryRow(ctx, `SELECT
			coalesce(sum(CASE origem WHEN 'migracao' THEN quantidade WHEN 'estorno_migracao' THEN -quantidade END), 0) > 0,
			coalesce(bool_or(origem NOT IN ('migracao', 'estorno_migracao')), false),
			coalesce(bool_or(origem = 'estorno_migracao'), false)
		FROM estoque_movimentos WHERE item_id = $1 AND loja_id = $2`, item, loja).Scan(&jaMigrado, &movimentado, &desfeito)
	return jaMigrado, movimentado, desfeito, err
}
