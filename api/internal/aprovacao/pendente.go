package aprovacao

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// AindaEsperaDe diz se o pedido de aprovação ainda espera a decisão desta pessoa e devolve a loja dele: nem decidido nem vencido, ela
// ainda não votou e, se o pedido já subiu de nível, ela ainda pode decidir. É o que a fila de mensagens confere antes de mandar o aviso
// que esperou (APROV-01; mensageria.ConferirNoEnvio). No primeiro nível vale a mesma lista do sino, sem conferir a alçada de cada um.
func AindaEsperaDe(ctx context.Context, tx pgx.Tx, id, pessoa uuid.UUID) (uuid.UUID, bool, error) {
	var loja uuid.UUID
	err := tx.QueryRow(ctx, `SELECT a.loja_id FROM aprovacoes a WHERE a.id = $1 AND a.estado = 'pendente' AND (a.expira_em IS NULL OR a.expira_em > now())
		AND NOT EXISTS (SELECT 1 FROM aprovacao_votos v WHERE v.aprovacao_id = a.id AND v.usuario_id = $2)
		AND (a.nivel <= 1 OR app_aprovacao_elegivel(a.id, $2))`, id, pessoa).Scan(&loja)
	if errors.Is(err, pgx.ErrNoRows) {
		return loja, false, nil
	}
	return loja, err == nil, err
}
