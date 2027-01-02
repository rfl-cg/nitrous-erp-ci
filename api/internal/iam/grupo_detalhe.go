package iam

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

type GrupoUsuario struct {
	ID            uuid.UUID  `json:"id"`
	Nome          string     `json:"nome"`
	Email         string     `json:"email"`
	FuncionarioID *uuid.UUID `json:"funcionario_id"`
	// Verificação em duas etapas (YT-04): se a pessoa já ligou, desde quando e quantos códigos de recuperação sobraram.
	DuasEtapas       bool       `json:"duas_etapas"`
	DuasEtapasEm     *time.Time `json:"duas_etapas_em"`
	CodigosRestantes int        `json:"codigos_restantes"`
}
type GrupoDetalhe struct {
	Grupo
	CriadoEm     time.Time      `json:"criado_em"`
	AtualizadoEm *time.Time     `json:"atualizado_em"`
	CriadoPor    *string        `json:"criado_por"`
	Usuarios     []GrupoUsuario `json:"usuarios"`
}

// ObterGrupo lê o grupo e seus usuários na mesma transação com RLS.
func (s *Service) ObterGrupo(ctx context.Context, id uuid.UUID) (GrupoDetalhe, error) {
	var g GrupoDetalhe
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return g, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT g.id,g.nome,g.permissoes,g.sistema,g.created_at,g.updated_at,u.nome,g.exige_2fa,g.tipo,g.negadas,g.descricao FROM grupos_acesso g LEFT JOIN users u ON u.id=g.created_by WHERE g.id=$1`, id).Scan(&g.ID, &g.Nome, &g.Permissoes, &g.Sistema, &g.CriadoEm, &g.AtualizadoEm, &g.CriadoPor, &g.ExigeDuasEtapas, &g.Tipo, &g.Negadas, &g.Descricao)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Grupo de acesso")
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT u.id,u.nome,u.email,f.id, t.user_id IS NOT NULL, t.ativada_em,
			(SELECT count(*) FROM usuario_2fa_codigos c WHERE c.user_id = u.id AND c.usado_em IS NULL)::int
			FROM users u LEFT JOIN funcionarios f ON f.user_id=u.id AND f.deleted_at IS NULL
			LEFT JOIN usuario_2fa t ON t.user_id = u.id AND t.ativada_em IS NOT NULL WHERE u.grupo_id=$1 ORDER BY u.nome,u.id`, id)
		if err != nil {
			return err
		}
		g.Usuarios, err = pgx.CollectRows(rows, pgx.RowToStructByPos[GrupoUsuario])
		return err
	})
	return g, err
}
