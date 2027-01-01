package iam

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/seguranca"
)

const intervaloDelegacoes = time.Minute

// IniciarDelegacoes liga a rotina que avisa quando uma delegação começa e quando termina (§18 item 7). Nada dela decide acesso: o acesso é
// reavaliado a cada requisição; aqui só saem os avisos, uma vez por delegação.
func (s *Service) IniciarDelegacoes(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "delegações: avisos", Monitor: observ.MonitorIntervalo("delegacoes-avisos", intervaloDelegacoes, 3, 10), AtrasoInicial: 50 * time.Second, Intervalo: intervaloDelegacoes}, func(ctx context.Context) error {
		_, err := s.RodarAvisosDelegacao(ctx)
		return err
	})
}

// RodarAvisosDelegacao envia os avisos de início e de fim pendentes, empresa por empresa (o nitrous_sys só descobre as empresas).
func (s *Service) RodarAvisosDelegacao(ctx context.Context) (int, error) {
	var empresas []uuid.UUID
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT app_delegacoes_a_avisar($1)`, s.Now())
		if err != nil {
			return err
		}
		empresas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	}); err != nil {
		return 0, fmt.Errorf("listar empresas com aviso de delegação: %w", err)
	}
	var primeiro error
	for _, id := range empresas {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Avisos de delegação", Tipo: "sistema", Canal: "agendador", TodasLojas: true})
		if err := s.db.Tx(c, func(tx pgx.Tx) error { return s.avisarDelegacoes(c, tx) }); err != nil {
			slog.ErrorContext(ctx, "delegações: avisos", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return len(empresas), primeiro
}

func (s *Service) avisarDelegacoes(ctx context.Context, tx pgx.Tx) error {
	agora := s.Now()
	for _, m := range []struct{ coluna, quando, tipo, titulo string }{
		{"avisou_inicio_em", "inicio", seguranca.DelegacaoIniciada, "Delegação de acesso começou"},
		{"avisou_fim_em", "fim", seguranca.DelegacaoEncerrada, "Delegação de acesso terminou"},
	} {
		// x:ok sql: coluna e quando vêm da tabela literal acima
		rows, err := tx.Query(ctx, `UPDATE delegacoes SET `+m.coluna+` = now() WHERE revogada_em IS NULL AND `+m.quando+` <= $1 AND `+m.coluna+` IS NULL
			RETURNING id, de_usuario_id, para_usuario_id, fim`, agora)
		if err != nil {
			return err
		}
		type linha struct {
			id, de, para uuid.UUID
			fim          time.Time
		}
		ls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
			var l linha
			return l, r.Scan(&l.id, &l.de, &l.para, &l.fim)
		})
		if err != nil {
			return err
		}
		for _, l := range ls {
			if m.quando == "fim" && agora.Sub(l.fim) > 24*time.Hour {
				continue // aviso velho demais (empresa sem rotina por dias): não vale mais
			}
			if _, err := seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: m.tipo, Chave: "delegacao:" + l.id.String() + ":" + m.quando, UserID: l.para, Titulo: m.titulo,
				Texto: "De " + s.nomeDe(ctx, tx, l.de) + " para " + s.nomeDe(ctx, tx, l.para) + ".", Tambem: []uuid.UUID{l.de, l.para}}); err != nil {
				return err
			}
		}
	}
	return nil
}
