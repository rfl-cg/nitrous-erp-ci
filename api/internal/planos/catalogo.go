package planos

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// chaveCatalogo é a trava do catálogo de planos (SAAS-01A). Quem grava o catálogo ou muda o plano de uma empresa a toma exclusiva; quem
// cria uma empresa com um plano escolhido a toma compartilhada, para o plano não sair de uso entre a conferência e a gravação.
const chaveCatalogo = `hashtextextended('plataforma_catalogo', 0)`

// TravarCatalogo serializa as gravações do catálogo, até o fim da transação.
func TravarCatalogo(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+chaveCatalogo+`)`)
	return err
}

// TravarPlanoDisponivel segura o catálogo e confere, na transação que cria a empresa, que o plano escolhido continua ativo.
func TravarPlanoDisponivel(ctx context.Context, tx pgx.Tx, codigo string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(`+chaveCatalogo+`)`); err != nil {
		return err
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT app_plano_disponivel($1)`, codigo).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apperr.Invalid(map[string]string{"plano": "Escolha um plano do catálogo."})
	}
	return nil
}
