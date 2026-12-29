package cadastros

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/storage"
)

// EmailComLogo põe a logomarca da loja na mensagem, dentro da transação do chamador (sem abrir outra).
// Sem logo, ou com falha ao lê-la, a mensagem segue sem ela.
func EmailComLogo(ctx context.Context, tx pgx.Tx, st storage.Storage, loja uuid.UUID, msg mail.Msg) mail.Msg {
	msg.LojaID = loja
	logo, err := LogoNaTransacao(ctx, tx, st, loja)
	if err != nil {
		return msg
	}
	return mail.ComLogomarca(msg, logo)
}
