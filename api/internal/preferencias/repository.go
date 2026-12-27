package preferencias

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// O isolamento entre empresas é do RLS (tenant_id = app_tenant()); o entre pessoas, do user_id em toda consulta.

func listar(ctx context.Context, tx pgx.Tx, user uuid.UUID) (map[string][]byte, error) {
	rows, err := tx.Query(ctx, `SELECT chave, valor FROM usuario_preferencias_ui WHERE user_id = $1`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var chave string
		var valor []byte
		if err := rows.Scan(&chave, &valor); err != nil {
			return nil, err
		}
		out[chave] = valor
	}
	return out, rows.Err()
}

func gravar(ctx context.Context, tx pgx.Tx, user uuid.UUID, chave string, valor []byte) error {
	_, err := tx.Exec(ctx, `INSERT INTO usuario_preferencias_ui (tenant_id, user_id, chave, valor) VALUES (app_tenant(), $1, $2, $3)
		ON CONFLICT (tenant_id, user_id, chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, user, chave, string(valor))
	return err
}

func apagar(ctx context.Context, tx pgx.Tx, user uuid.UUID, chave string) error {
	_, err := tx.Exec(ctx, `DELETE FROM usuario_preferencias_ui WHERE user_id = $1 AND chave = $2`, user, chave)
	return err
}
