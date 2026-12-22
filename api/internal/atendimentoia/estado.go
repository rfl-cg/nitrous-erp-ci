package atendimentoia

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
)

// DefinirEstado devolve a conversa à IA («auto») ou assume por uma pessoa («humano»: a IA se cala; volta sozinha depois de 12 h sem resposta humana).
func (s *Service) DefinirEstado(ctx context.Context, id uuid.UUID, estado string) error {
	if err := perms.Require(ctx, mensageria.PermConversasResponder); err != nil {
		return err
	}
	if estado != "auto" && estado != "humano" {
		return apperr.InvalidMsg("Estado inválido.")
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := tx.Exec(ctx, `UPDATE msg_conversas SET ia_estado = $2, ia_motivo = '', ia_estado_em = now() WHERE id = $1`, id, estado)
		if err != nil {
			return err
		}
		if n.RowsAffected() == 0 {
			return apperr.NotFound("Conversa")
		}
		return audit.Log(ctx, tx, "conversa_mensagem", id, map[string]string{"auto": "devolvida_a_ia", "humano": "assumida"}[estado], nil)
	})
}
