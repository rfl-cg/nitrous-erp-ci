package aprovacao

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
)

const (
	atrasoPrazos     = 45 * time.Second
	intervaloPrazos  = time.Minute
	tempoMaxEmpresaP = 20 * time.Second
)

// Iniciar liga a rotina dos prazos das aprovações (expirar, escalar), com check-in no monitor de crons do Sentry.
// A leitura (lista, situação) não grava nada: quem fecha os prazos é esta rotina e, na hora de decidir ou consumir, a conferência preguiçosa.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "aprovações: prazos", Monitor: observ.MonitorIntervalo("aprovacoes-prazos", intervaloPrazos, 3, 10), AtrasoInicial: atrasoPrazos, Intervalo: intervaloPrazos}, func(ctx context.Context) error {
		_, err := s.RodarPrazos(ctx)
		return err
	})
}

// RodarPrazos fecha, em cada empresa com prazo vencido, as aprovações vencidas e escala as sem decisão. O nitrous_sys só descobre as
// empresas (função app_aprovacoes_vencidas, migration 1705); o resto roda na transação da empresa, sob RLS. Erro de uma não para as outras.
func (s *Service) RodarPrazos(ctx context.Context) (int, error) {
	var empresas []uuid.UUID
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT app_aprovacoes_vencidas(now())`)
		if err != nil {
			return err
		}
		empresas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	}); err != nil {
		return 0, fmt.Errorf("listar empresas com aprovação vencida: %w", err)
	}
	var primeiro error
	for _, id := range empresas {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Prazos das aprovações", Tipo: "sistema", Canal: "agendador", TodasLojas: true})
		c, cancelar := context.WithTimeout(c, tempoMaxEmpresaP)
		err := s.txComLinks(c, func(s *Service, tx pgx.Tx) error { return s.atualizar(c, tx, nil, nil) })
		cancelar()
		if err != nil {
			slog.ErrorContext(ctx, "aprovações: prazos", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return len(empresas), primeiro
}
