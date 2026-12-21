package perms

import (
	"context"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// RequireHumano exige a permissão e que a decisão venha de uma pessoa logada: chave de API e OAuth (agentes) nunca,
// mesmo que a permissão tenha vindo no escopo. Vale para as decisões de aprovador (exceção ao fechamento, alçada).
func RequireHumano(ctx context.Context, perm, msg string) error {
	if err := Require(ctx, perm); err != nil {
		return err
	}
	if p := authctx.Atual(ctx); p.Tipo != "usuario" {
		return apperr.Forbidden(msg)
	}
	return nil
}
