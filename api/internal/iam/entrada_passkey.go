package iam

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// EntrarComPasskey abre a sessão de quem acabou de provar uma passkey (console do dono). A assinatura é conferida por quem chama
// (plataforma); aqui valem as mesmas regras do fim do login com senha e código: conta ativa, horário, empresa não suspensa,
// aparelho não bloqueado, loja e auditoria do acesso.
func (s *Service) EntrarComPasskey(ctx context.Context, uid uuid.UUID) (Tokens, error) {
	var u usuarioSessao
	var loja uuid.UUID
	var tk Tokens
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = s.carregar(ctx, tx, "u.id = $1 FOR UPDATE OF u", uid)
		if err == pgx.ErrNoRows || (err == nil && !u.emailConfirmado) {
			return apperr.Unauthorized("Não foi possível entrar com a passkey.")
		}
		if err != nil {
			return err
		}
		if err := s.checarAcesso(ctx, u); err != nil {
			return err
		}
		if loja, err = s.lojaDaEntrada(ctx, tx, u.id, uuid.Nil); err != nil {
			return err
		}
		tk, err = s.emitirEntrada(ctx, tx, u, loja)
		return err
	})
	if err != nil {
		return Tokens{}, err
	}
	return s.posEntrada(ctx, u, loja, tk)
}
