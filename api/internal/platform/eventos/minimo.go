package eventos

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PublicarMinimo avisa no cruzamento para baixo. O movimento já travou a linha de estoque,
// que também é travada pela varredura antes de registrar a marca do mesmo episódio.
func PublicarMinimo(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID, saldo, minimo string) error {
	if semEventos(ctx) { // DEMO-01: sem evento, também sem a marca que o consumiria (o aviso de um dado real não pode ser gasto aqui)
		return nil
	}
	marca, err := tx.Exec(ctx, `INSERT INTO evento_marcas (tenant_id, chave)
		VALUES (app_tenant(), evento_chave_minimo($1, $2)) ON CONFLICT DO NOTHING`, item, loja)
	if err != nil || marca.RowsAffected() == 0 {
		return err
	}
	return PublicarNaLoja(ctx, tx, EstoqueAbaixoDoMinimo, item, &loja, map[string]any{
		"id": item, "loja_id": loja, "saldo": saldo, "minimo": minimo,
	})
}
