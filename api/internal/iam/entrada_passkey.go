package iam

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// EntrarComPasskey abre a sessão de quem acabou de provar uma passkey (console do dono). A assinatura é conferida por quem chama
// (plataforma); o resto é o fim do login de sempre (concluirEntrada). antes roda na transação da sessão, com a pessoa travada.
func (s *Service) EntrarComPasskey(ctx context.Context, uid uuid.UUID, antes func(context.Context, pgx.Tx) error) (Tokens, error) {
	return s.concluirEntrada(ctx, uid, uuid.Nil, func(_ context.Context, _ pgx.Tx, u usuarioSessao, err error) error {
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !u.emailConfirmado) {
			return apperr.Unauthorized("Não foi possível entrar com a passkey.")
		}
		return err
	}, func(ctx context.Context, tx pgx.Tx, _ usuarioSessao) error { return antes(ctx, tx) })
}
