package eventos

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Conta importada de outro sistema (migração do GestãoClick): ela entra com a data que tinha, muitas vezes já vencida, e nada pode
// ser avisado nem cobrado por causa da importação. A régua de cobrança nunca a cobra (contaNaoImportada, na janela da régua) e os
// avisos de «vencido» e «vencendo» que já valeriam no dia da importação nascem marcados como enviados. O que vencer depois segue
// como qualquer conta.
func MarcarContaImportadaTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, hoje string) error {
	_, err := tx.Exec(ctx, `INSERT INTO evento_marcas (tenant_id, chave, expira_em)
		SELECT app_tenant(), t.tipo || ':' || l.id || ':' || l.vencimento, greatest(l.vencimento, $2::date) + $3::int
		FROM lancamentos l CROSS JOIN (VALUES ($4::text), ($5::text)) t(tipo)
		WHERE l.id = $1
		  AND ((t.tipo = $4 AND l.vencimento < $2::date)
		    OR (t.tipo = $5 AND l.vencimento <= $2::date + coalesce((SELECT antecedencia_dias FROM eventos_tempo WHERE tenant_id = app_tenant()), 3)))
		ON CONFLICT DO NOTHING`, id, hoje, JanelaVencido, LancamentoVencido, LancamentoVencendo)
	return err
}

// contaNaoImportada tira da régua de cobrança (envio ao cliente) as contas que vieram da migração do GestãoClick.
const contaNaoImportada = `NOT EXISTS (SELECT 1 FROM migracao_gc_ids mg WHERE mg.tenant_id = l.tenant_id AND mg.nitrous_id = l.id
		  AND mg.recurso IN ('contas_receber', 'contas_pagar'))`
