package edicao

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Configuracao identifica o conjunto que um formulário de configuração edita.
type Configuracao string

const (
	Gerais      Configuracao = "gerais"
	AvisosEmail Configuracao = "avisos_email"
	Email       Configuracao = "email"
	Fechamento  Configuracao = "fechamento"
	MCP         Configuracao = "mcp"
)

// Ler serializa a leitura da versão e dos campos com os salvamentos do mesmo editor.
func (c Configuracao) Ler(ctx context.Context, tx pgx.Tx, atual *time.Time) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(hashtext('versao:' || $1), hashtext(app_tenant()::text))`, string(c)); err != nil {
		return err
	}
	return c.ler(ctx, tx, atual)
}

func (c Configuracao) ler(ctx context.Context, tx pgx.Tx, atual *time.Time) error {
	return tx.QueryRow(ctx, `SELECT coalesce((versoes_configuracao->>$1)::timestamptz, created_at) FROM tenants WHERE id=app_tenant()`, string(c)).Scan(atual)
}

func (c Configuracao) Conferir(ctx context.Context, tx pgx.Tx, esperada *time.Time) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('versao:' || $1), hashtext(app_tenant()::text))`, string(c)); err != nil {
		return err
	}
	var atual time.Time
	if err := c.ler(ctx, tx, &atual); err != nil {
		return err
	}
	return Conferir(esperada, atual)
}

func (c Configuracao) Avancar(ctx context.Context, tx pgx.Tx, atual *time.Time) error {
	return tx.QueryRow(ctx, `UPDATE tenants SET versoes_configuracao = jsonb_set(versoes_configuracao, ARRAY[$1],
		to_jsonb(greatest(clock_timestamp(), coalesce((versoes_configuracao->>$1)::timestamptz, created_at) + interval '1 microsecond')))
		WHERE id=app_tenant() RETURNING (versoes_configuracao->>$1)::timestamptz`, string(c)).Scan(atual)
}
