package sqlforma

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// RecusaUnicaPermitida recusa excluir a única forma permitida a um funcionário (regra de venda): a lista dele ficaria vazia
// (ON DELETE CASCADE), e lista vazia libera todas. Vale nas duas telas que excluem forma, Vendas e Financeiro, logo antes do DELETE.
//
// Antes de olhar, trava até o fim da transação, na mesma ordem de quem salva as regras (cadastros.SalvarRegrasVenda: a forma,
// depois a regra do funcionário), para não haver deadlock:
//  1. a forma: quem está permitindo esta forma a alguém termina antes, ou passa a não a encontrar;
//  2. a regra de cada funcionário que a permite: duas exclusões ao mesmo tempo entram em fila e a segunda já vê a lista estreitada.
func RecusaUnicaPermitida(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	for _, trava := range []string{
		`SELECT 1 FROM formas_pagamento WHERE id = $1 FOR UPDATE`,
		`SELECT 1 FROM funcionario_regras_venda WHERE funcionario_id IN (SELECT funcionario_id FROM funcionario_regra_formas WHERE forma_id = $1)
		ORDER BY funcionario_id FOR UPDATE`,
	} {
		if _, err := tx.Exec(ctx, trava, id); err != nil {
			return err
		}
	}
	var unica bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM funcionario_regra_formas r JOIN funcionarios f ON f.id = r.funcionario_id AND f.deleted_at IS NULL
		WHERE r.forma_id = $1 AND NOT EXISTS (SELECT 1 FROM funcionario_regra_formas o WHERE o.funcionario_id = r.funcionario_id AND o.forma_id <> r.forma_id))`, id).Scan(&unica); err != nil {
		return err
	}
	if unica {
		return apperr.Conflict("Esta é a única forma de pagamento permitida a um funcionário: sem ela, ele poderia usar todas. Altere as formas permitidas no cadastro do funcionário,  ou desative a forma.")
	}
	return nil
}
