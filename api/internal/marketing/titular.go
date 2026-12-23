package marketing

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
)

// BloquearTitular (CAD-02, direitos do titular): revoga o consentimento de promoção do cliente (e de quem divide o e-mail) e põe o
// e-mail na lista de bloqueio como «pedido». Roda na transação de quem chama; reaproveita o registro de consentimento e a trava do endereço.
func (s *Service) BloquearTitular(ctx context.Context, tx pgx.Tx, id uuid.UUID, detalhe string) error {
	c, err := travarClienteEmail(ctx, tx, id)
	if err != nil {
		return err
	}
	p := authctx.Atual(ctx)
	var usuario *uuid.UUID
	if p.UserID != uuid.Nil {
		usuario = &p.UserID
	}
	in := AlterarConsentimentoEmail{Ativo: false, Origem: "privacidade", Detalhe: detalhe}
	if err := gravarConsentimento(ctx, tx, id, c, in, usuario, "", "", false); err != nil {
		return err
	}
	if c.email == "" {
		return nil
	}
	if err := revogarEndereco(ctx, tx, c.email, in, "", ""); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO mk_bloqueios (email_normalizado, motivo, cliente_id, criado_por) VALUES ($1, 'pedido', $2, $3)
		ON CONFLICT (tenant_id, email_normalizado) DO UPDATE SET motivo = 'pedido'`, c.email, id, usuario)
	return err
}
