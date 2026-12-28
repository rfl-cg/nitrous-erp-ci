package edicao

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// ConferirLoja serializa os editores que escrevem em tabelas diferentes da mesma loja.
// A trava também vale para clientes antigos e permite as verificações de FK das operações da loja.
func ConferirLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, esperada *time.Time) error {
	var atual time.Time
	err := tx.QueryRow(ctx, `SELECT updated_at FROM lojas WHERE id=$1 FOR NO KEY UPDATE`, loja).Scan(&atual)
	if err == pgx.ErrNoRows {
		return apperr.NotFound("Loja")
	}
	if err != nil {
		return err
	}
	return Conferir(esperada, atual)
}
