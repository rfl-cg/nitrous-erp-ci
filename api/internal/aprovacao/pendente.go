package aprovacao

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// AindaPendente diz se o pedido de aprovação ainda espera decisão (nem decidido, nem vencido). É o que a fila de mensagens confere antes
// de mandar o aviso que esperou o fim do horário de silêncio (APROV-01; mensageria.ConferirNoEnvio).
func AindaPendente(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	var vale bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM aprovacoes WHERE id = $1 AND estado = 'pendente' AND (expira_em IS NULL OR expira_em > now()))`, id).Scan(&vale)
	return vale, err
}
