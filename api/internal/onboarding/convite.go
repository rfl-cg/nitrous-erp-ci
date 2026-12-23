package onboarding

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/implantacao"
)

// passoConvite é a marca do fluxo curto (ONB-03, §3), criada junto com o convite (platform/implantacao). Não é um passo do
// progresso: «pendente» abre o fluxo sozinho; «feito» ou «pulado» não abrem mais.
const passoConvite = implantacao.PassoConvite

func lerConvite(ctx context.Context, tx pgx.Tx, user uuid.UUID) (*ConviteOnboarding, error) {
	var c ConviteOnboarding
	err := tx.QueryRow(ctx, `SELECT o.estado = 'pendente', g.nome,
			coalesce((SELECT a.ator_nome FROM audit_log a WHERE a.entidade = 'usuario' AND a.entidade_id = u.id AND a.acao = 'convite_enviado' ORDER BY a.created_at DESC LIMIT 1), '')
		FROM onboarding_passos o JOIN users u ON u.id = o.user_id JOIN grupos_acesso g ON g.id = u.grupo_id
		WHERE o.user_id = $1 AND o.passo = $2`, user, passoConvite).Scan(&c.Pendente, &c.Grupo, &c.Quem)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// marcarConvite encerra (ou reabre) o fluxo curto de quem foi convidado. «pulado» marca também o que faltava dos passos da pessoa.
func (s *Service) marcarConvite(ctx context.Context, p authctx.Principal, estado string) (StatusOnboarding, error) {
	if estado != "feito" && estado != "pulado" && estado != "pendente" {
		return StatusOnboarding{}, apperr.Invalid(map[string]string{"estado": "Use feito, pulado ou pendente."})
	}
	var out StatusOnboarding
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := ler(ctx, tx, p)
		if err != nil {
			return err
		}
		if atual.Convite == nil {
			return apperr.NotFound("Convite")
		}
		if estado == "pulado" {
			for _, ps := range atual.Passos {
				if ps.Escopo != "pessoa" || !ps.Contado || ps.Estado != "pendente" {
					continue
				}
				d, _ := achar(ps.ID)
				if err := gravar(ctx, tx, p.UserID, d, "pulado"); err != nil {
					return err
				}
			}
		}
		if err := gravar(ctx, tx, p.UserID, def{id: passoConvite, pessoa: true}, estado); err != nil {
			return err
		}
		out, err = ler(ctx, tx, p)
		return err
	})
	return out, err
}
