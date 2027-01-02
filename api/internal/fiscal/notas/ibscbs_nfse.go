package notas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
)

// DesfazerIBSCBSProducao tira a liberação do IBS/CBS da NFS-e de produção da loja (rtc-55) quando o regime tributário ou o modo dela
// mudam, na mesma transação da mudança: a produção nunca volta a enviar sem o administrador ligar de novo.
func DesfazerIBSCBSProducao(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
	tag, err := tx.Exec(ctx, `UPDATE nfse_lojas SET ibscbs_producao = false, updated_at = now() WHERE loja_id = $1 AND ibscbs_producao`, loja)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return audit.Log(ctx, tx, "nfse_loja", loja, "ibscbs_producao_desligada", map[string]any{"loja": loja})
}
