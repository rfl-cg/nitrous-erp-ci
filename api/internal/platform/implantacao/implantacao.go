// Package implantacao guarda as marcas do checklist de implantação (YT-09) que não saem de um dado próprio: o plano de
// contas e as formas de pagamento nascem prontos, então o serviço marca o passo quando uma pessoa mexe no cadastro.
package implantacao

import (
	"context"

	"github.com/jackc/pgx/v5"
)

const (
	PlanoContas     = "plano_contas"
	FormasPagamento = "formas_pagamento"
)

// Marcar registra o passo como revisado na empresa do contexto (idempotente), dentro da transação de quem mexeu.
func Marcar(ctx context.Context, tx pgx.Tx, passo string) error {
	_, err := tx.Exec(ctx, `INSERT INTO tenant_config (tenant_id, implantacao_revisados) VALUES (app_tenant(), ARRAY[$1]::text[])
		ON CONFLICT (tenant_id) DO UPDATE SET implantacao_revisados = tenant_config.implantacao_revisados || $1::text
		WHERE NOT ($1::text = ANY(tenant_config.implantacao_revisados))`, passo)
	return err
}
