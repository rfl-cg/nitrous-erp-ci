package iam

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Inclui a revogação agendada para o fim do expediente. Estes fluxos usam o
// instante da transação. A rotação concorrente usa statement_timestamp().
const revogarDoUsuario = `UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND (revoked_at IS NULL OR revoked_at > now())`

// RevogarSessoes encerra todas as sessões do usuário na transação atual.
func RevogarSessoes(ctx context.Context, tx pgx.Tx, uid uuid.UUID) error {
	_, err := tx.Exec(ctx, revogarDoUsuario, uid)
	return err
}

// Na troca da própria senha só o token atual ainda não rotacionado sobrevive.
func revogarOutrasSessoes(ctx context.Context, tx pgx.Tx, uid uuid.UUID, hashAtual string) error {
	_, err := tx.Exec(ctx, revogarDoUsuario+` AND (token_hash <> $2 OR rotated_at IS NOT NULL)`, uid, hashAtual)
	return err
}

// RevogarSessoesDe encerra, de uma vez, todas as sessões dos usuários dados e devolve quantas estavam abertas (CD-45).
func RevogarSessoesDe(ctx context.Context, tx pgx.Tx, uids []uuid.UUID) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `WITH r AS (UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = ANY($1) AND (revoked_at IS NULL OR revoked_at > now()) RETURNING family_id, expires_at)
		SELECT count(DISTINCT family_id) FILTER (WHERE expires_at > now())::int FROM r`, uids).Scan(&n)
	return n, err
}
