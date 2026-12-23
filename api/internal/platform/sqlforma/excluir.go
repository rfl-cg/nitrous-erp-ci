package sqlforma

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// RecusaUnicaPermitida recusa excluir a única forma permitida a um funcionário (regra de venda): a lista dele ficaria vazia
// (ON DELETE CASCADE), e lista vazia libera todas. Vale nas duas telas que excluem forma, Vendas e Financeiro.
func RecusaUnicaPermitida(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var unica bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM funcionario_regra_formas r JOIN funcionarios f ON f.id = r.funcionario_id AND f.deleted_at IS NULL
		WHERE r.forma_id = $1 AND NOT EXISTS (SELECT 1 FROM funcionario_regra_formas o WHERE o.funcionario_id = r.funcionario_id AND o.forma_id <> r.forma_id))`, id).Scan(&unica); err != nil {
		return err
	}
	if unica {
		return apperr.Conflict("Esta é a única forma de pagamento permitida a um funcionário: sem ela, ele poderia usar todas. Troque as formas permitidas no cadastro do funcionário, ou desative a forma.")
	}
	return nil
}
