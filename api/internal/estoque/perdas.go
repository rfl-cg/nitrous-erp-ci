package estoque

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
)

// OE-09: perda e descarte com motivo. É uma saída de estoque (um ajuste de saída) que guarda o motivo e entra no razão de
// movimentos com a origem "perda", ao custo do produto na hora. O ajuste comum continua como era.

// MotivoPerdaEstoque é um motivo da lista da empresa (quebra, vencimento, furto, amostra, uso interno).
type MotivoPerdaEstoque struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	EmUso        int       `json:"em_uso" doc:"Perdas que usam este motivo"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type MotivoPerdaEstoqueInput struct {
	edicao.Precondicao
	Nome string `json:"nome" minLength:"1" maxLength:"60"`
}

// PerdaInput é o corpo de POST /ajustes-estoque/perdas.
type PerdaInput struct {
	MotivoID    uuid.UUID      `json:"motivo_id" doc:"Motivo da lista da empresa (GET /motivos-perda-estoque)"`
	Observacoes string         `json:"observacoes,omitempty" required:"false" maxLength:"2000"`
	Itens       []ItemQtdInput `json:"itens" minItems:"1" maxItems:"500"`
}

// ListarMotivosPerda devolve os motivos da empresa (os cinco padrão nascem com a empresa e na migração; a consulta nunca grava).
func (s *Service) ListarMotivosPerda(ctx context.Context) ([]MotivoPerdaEstoque, error) {
	if err := perms.Require(ctx, "estoque.auxiliares.ver|estoque.ajustes.ver"); err != nil {
		return nil, err
	}
	out := []MotivoPerdaEstoque{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT m.id, m.nome, (SELECT count(*) FROM estoque_ajustes a WHERE a.motivo_id = m.id)::int, m.updated_at FROM motivos_perda_estoque m ORDER BY m.ordem, m.nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MotivoPerdaEstoque])
		return err
	})
	if out == nil {
		out = []MotivoPerdaEstoque{}
	}
	return out, err
}

func (s *Service) SalvarMotivoPerda(ctx context.Context, id uuid.UUID, in MotivoPerdaEstoqueInput) (MotivoPerdaEstoque, error) {
	acao := "estoque.auxiliares.criar"
	if id != uuid.Nil {
		acao = "estoque.auxiliares.editar"
	}
	if err := perms.Require(ctx, acao); err != nil {
		return MotivoPerdaEstoque{}, err
	}
	out := MotivoPerdaEstoque{Nome: strings.TrimSpace(in.Nome)}
	if out.Nome == "" {
		return out, apperr.Invalid(map[string]string{"nome": "Informe o motivo."})
	}
	acaoSalvar := "atualizado"
	if id == uuid.Nil {
		acaoSalvar = "criado"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM motivos_perda_estoque WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "motivo_perda_estoque", id, acaoSalvar, map[string]any{"nome": out.Nome})
			}
		}()
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			err := tx.QueryRow(ctx, `INSERT INTO motivos_perda_estoque (id, tenant_id, nome, ordem) VALUES ($1, app_tenant(), $2, (SELECT coalesce(max(ordem), 0) + 1 FROM motivos_perda_estoque)) RETURNING updated_at`, id, out.Nome).Scan(&out.AtualizadoEm)
			out.ID = id
			return duplicado(err)
		}
		if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Motivo", `SELECT updated_at FROM motivos_perda_estoque WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `UPDATE motivos_perda_estoque SET nome = $2 WHERE id = $1 RETURNING updated_at`, id, out.Nome).Scan(&out.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Motivo")
		}
		if err != nil {
			return duplicado(err)
		}
		out.ID = id
		return nil
	})
	return out, err
}

func duplicado(err error) error {
	return db.UnicaEmCampo(err, "nome", "Já existe um motivo com este nome.", "motivos_perda_estoque_tenant_id_nome_key")
}

func (s *Service) ExcluirMotivoPerda(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "estoque.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "motivo_perda_estoque", id, "excluido", nil)
			}
		}()
		var usado bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM estoque_ajustes WHERE motivo_id = $1)`, id).Scan(&usado); err != nil {
			return err
		}
		if usado {
			return apperr.Conflict("Há perdas com este motivo; ele não pode ser excluído.")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM motivos_perda_estoque WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Motivo")
		}
		return err
	})
}

// CriarPerda registra a saída de estoque por perda: quebra, vencimento, furto, amostra ou uso interno.
func (s *Service) CriarPerda(ctx context.Context, in PerdaInput) (Ajuste, error) {
	return s.criarAjuste(ctx, AjusteInput{Tipo: "saida", Observacoes: in.Observacoes, Itens: in.Itens}, &in.MotivoID)
}
