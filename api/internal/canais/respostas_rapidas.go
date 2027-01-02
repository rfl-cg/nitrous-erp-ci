package canais

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

// CV-09: respostas rápidas (modelos de texto da empresa). Valem para todas as contas; o texto passa pelas regras do canal quando é enviado.

const maxRespostasRapidas = 50

type RespostaRapida struct {
	ID     uuid.UUID `json:"id"`
	Titulo string    `json:"titulo"`
	Texto  string    `json:"texto"`
	Ordem  int       `json:"ordem"`
}

type RespostaRapidaIn struct {
	Titulo string `json:"titulo" minLength:"1" maxLength:"60" doc:"Nome curto que aparece no botão"`
	Texto  string `json:"texto" minLength:"1" maxLength:"2000" doc:"Texto da resposta; sem telefone, e-mail ou endereço de site (os canais bloqueiam)"`
}

func (s *Service) ListarRespostasRapidas(ctx context.Context) ([]RespostaRapida, error) {
	if err := perms.Require(ctx, PermPerguntasVer); err != nil {
		return nil, err
	}
	out := []RespostaRapida{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, titulo, texto, ordem FROM mkt_respostas_rapidas ORDER BY ordem, created_at, id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RespostaRapida
			if err := rows.Scan(&r.ID, &r.Titulo, &r.Texto, &r.Ordem); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

func validarRespostaRapida(in RespostaRapidaIn) (RespostaRapidaIn, error) {
	in.Titulo, in.Texto = strings.TrimSpace(in.Titulo), strings.TrimSpace(in.Texto)
	f := apperr.Fields{}
	if n := utf8.RuneCountInString(in.Titulo); n < 1 || n > 60 {
		f.Add("titulo", "Informe um nome de até 60 caracteres.")
	}
	if n := utf8.RuneCountInString(in.Texto); n < 1 || n > 2000 {
		f.Add("texto", "Informe o texto, de até 2000 caracteres.")
	} else if c := ContatoNoTexto(in.Texto); c != "" {
		f.Add("texto", "Os canais não permitem "+c+" nas respostas. Remova-o do modelo.")
	}
	return in, f.Err()
}

func (s *Service) CriarRespostaRapida(ctx context.Context, in RespostaRapidaIn) (RespostaRapida, error) {
	if err := perms.Require(ctx, PermPerguntasResponder); err != nil {
		return RespostaRapida{}, err
	}
	in, err := validarRespostaRapida(in)
	if err != nil {
		return RespostaRapida{}, err
	}
	r := RespostaRapida{ID: uuid.Must(uuid.NewV7()), Titulo: in.Titulo, Texto: in.Texto}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('mkt_respostas_rapidas:' || app_tenant()::text))`); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*), COALESCE(max(ordem), 0) + 1 FROM mkt_respostas_rapidas`).Scan(&n, &r.Ordem); err != nil {
			return err
		}
		if n >= maxRespostasRapidas {
			return apperr.Conflict("Limite de 50 respostas rápidas. Exclua uma para criar outra.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mkt_respostas_rapidas (id, tenant_id, titulo, texto, ordem) VALUES ($1, app_tenant(), $2, $3, $4)`, r.ID, r.Titulo, r.Texto, r.Ordem); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_resposta_rapida", r.ID, "criada", nil)
	})
	return r, err
}

func (s *Service) EditarRespostaRapida(ctx context.Context, id uuid.UUID, in RespostaRapidaIn) (RespostaRapida, error) {
	if err := perms.Require(ctx, PermPerguntasResponder); err != nil {
		return RespostaRapida{}, err
	}
	in, err := validarRespostaRapida(in)
	if err != nil {
		return RespostaRapida{}, err
	}
	var r RespostaRapida
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `UPDATE mkt_respostas_rapidas SET titulo = $2, texto = $3, updated_at = $4 WHERE id = $1 RETURNING id, titulo, texto, ordem`, id, in.Titulo, in.Texto, time.Now()).
			Scan(&r.ID, &r.Titulo, &r.Texto, &r.Ordem); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_resposta_rapida", id, "alterada", nil)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, apperr.NotFound("Resposta rápida")
	}
	return r, err
}

func (s *Service) ExcluirRespostaRapida(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, PermPerguntasResponder); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM mkt_respostas_rapidas WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Resposta rápida")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "canal_resposta_rapida", id, "excluida", nil)
	})
}
