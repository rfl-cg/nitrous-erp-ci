// Package implantacao guarda as marcas do checklist de implantação (YT-09) que não saem de um dado próprio: o plano de
// contas e as formas de pagamento nascem prontos, então o serviço marca o passo quando uma pessoa mexe no cadastro. Guarda também a
// marca do fluxo curto de quem é convidado (ONB-03), que o convite (iam) cria e a configuração inicial lê.
package implantacao

import (
	"context"

	"github.com/google/uuid"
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

// PassoConvite é o passo de onboarding_passos que marca o fluxo curto do convidado (docs/modulos/onboarding.md §3).
const PassoConvite = "convidado"

// AbrirConvidado deixa o fluxo curto pendente para quem acabou de ser convidado, na transação do convite. Reenviar o convite não
// reabre o que a pessoa já terminou.
func AbrirConvidado(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO onboarding_passos (tenant_id, user_id, passo, estado) VALUES (app_tenant(), $1, $2, 'pendente')
		ON CONFLICT (tenant_id, user_id, passo) DO NOTHING`, userID, PassoConvite)
	return err
}

// ConvitePendente diz se o fluxo curto ainda deve abrir para a pessoa.
func ConvitePendente(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (bool, error) {
	var pendente bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM onboarding_passos WHERE user_id = $1 AND passo = $2 AND estado = 'pendente')`, userID, PassoConvite).Scan(&pendente)
	return pendente, err
}
