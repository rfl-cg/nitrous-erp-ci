package canais

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/retencao"
)

// Rodada faz uma passada dos trabalhadores: acha as empresas com trabalho vencido (única leitura entre empresas, por função
// SECURITY DEFINER que devolve só o id da empresa) e, em cada uma, com o principal da empresa e transações normais (RLS):
// enfileira a consulta de reserva das contas vencidas, transforma os avisos em jobs e executa os jobs. Devolve quantas
// tarefas (avisos e jobs) tratou. Várias instâncias da API podem rodar juntas: FOR UPDATE SKIP LOCKED e a reserva evitam
// o trabalho em dobro.
func (s *Service) Rodada(ctx context.Context) (int, error) {
	var empresas []uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT o_tenant FROM app_mkt_trabalho_vencido($1)`, s.cfg.Paralelo*8)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t uuid.UUID
			if err := rows.Scan(&t); err != nil {
				return err
			}
			empresas = append(empresas, t)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, err
	}
	var (
		mu    sync.Mutex
		total int
		wg    sync.WaitGroup
		fila  = make(chan uuid.UUID)
	)
	for range min(s.cfg.Paralelo, max(len(empresas), 1)) {
		wg.Add(1)
		jobs.Go(ctx, "canais: trabalhador", func() {
			defer wg.Done()
			for t := range fila {
				n := s.rodadaDaEmpresa(ctx, t)
				mu.Lock()
				total += n
				mu.Unlock()
			}
		})
	}
	for _, t := range empresas {
		fila <- t
	}
	close(fila)
	wg.Wait()
	return total, nil
}

func (s *Service) rodadaDaEmpresa(ctx context.Context, tenant uuid.UUID) int {
	n := 0
	if err := s.enfileirarSyncVencidos(ctx, tenant); err != nil && ctx.Err() == nil {
		observ.Falha(sistema(ctx, tenant), "canais.sync_vencidos", err)
		slog.ErrorContext(ctx, "canais: consulta de reserva", "err", err)
	}
	avisos, err := s.reservarAvisos(ctx, tenant)
	if err != nil && ctx.Err() == nil {
		observ.Falha(sistema(ctx, tenant), "canais.avisos", err)
		slog.ErrorContext(ctx, "canais: reservar avisos", "err", err)
	}
	for _, a := range avisos {
		s.processarAviso(ctx, tenant, a)
		jobs.Sinal(ctx)
		n++
	}
	reservados, err := s.reservarJobs(ctx, tenant)
	if err != nil && ctx.Err() == nil {
		observ.Falha(sistema(ctx, tenant), "canais.jobs", err)
		slog.ErrorContext(ctx, "canais: reservar jobs", "err", err)
	}
	for _, j := range reservados {
		if ctx.Err() != nil {
			s.concluirJob(ctx, tenant, j, context.Canceled) // devolve o job reservado à fila
			continue
		}
		s.processarJob(ctx, tenant, j)
		jobs.Sinal(ctx)
		n++
	}
	return n
}

// enfileirarSyncVencidos põe na fila a consulta de reserva das contas conectadas cujo intervalo (config.sync_min, padrão 15)
// venceu e que ainda não têm uma esperando ou em andamento.
func (s *Service) enfileirarSyncVencidos(ctx context.Context, tenant uuid.UUID) error {
	return s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO mkt_jobs (id, tenant_id, conta_id, tipo, alvo, chave_idempotencia, payload, proxima_em)
			SELECT gen_random_uuid(), c.tenant_id, c.id, 'sync', '', 'sync', '{}', now() FROM mkt_contas c
			WHERE c.situacao = 'conectada'
			  AND coalesce(c.ultima_sync_em, 'epoch') + make_interval(mins => greatest(coalesce(CASE WHEN c.config->>'sync_min' ~ '^[0-9]{1,4}$' THEN (c.config->>'sync_min')::int END, 15), 1)) <= now()
			  AND NOT EXISTS (SELECT 1 FROM mkt_jobs j WHERE j.conta_id = c.id AND j.tipo = 'sync' AND j.estado IN ('pendente', 'reservado'))
			ON CONFLICT DO NOTHING`)
		return err
	})
}

// Iniciar roda os trabalhadores até ctx terminar: rodadas seguidas enquanto há trabalho e Intervalo entre elas quando não há. O canal devolvido fecha quando tudo parou.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	jobs.Go(ctx, "canais: laço", func() {
		defer close(pronto)
		rotina := jobs.Rotina{Rotulo: "canais: rodada", Intervalo: s.cfg.Intervalo, ErroJaRegistrado: true}
		jobs.Anunciar(ctx, rotina)
		for ctx.Err() == nil {
			var n int
			err := jobs.Acompanhada(ctx, rotina, func(ctx context.Context) (e error) { n, e = s.Rodada(ctx); return e })
			if err != nil && ctx.Err() == nil {
				observ.Falha(ctx, "canais.rodada", err)
				slog.ErrorContext(ctx, "canais: rodada", "err", err)
			}
			if n > 0 && err == nil {
				continue
			}
			_ = espera.Dormir(ctx, s.cfg.Intervalo) // cancelado: o laço confere o contexto e sai
		}
	})
	return pronto
}

// Expurgar apaga os avisos e jobs concluídos com mais de RetencaoDias (e a atividade com mais de o triplo).
func (s *Service) Expurgar(ctx context.Context) error {
	_, err := s.expurgar(ctx)
	return err
}

func (s *Service) expurgar(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT app_mkt_expurgar($1)`, s.cfg.RetencaoDias).Scan(&n)
	})
	return n, err
}

// RotinaRetencao é a rotina dos canais no registro único (platform/retencao): a cada hora, a primeira um minuto depois da subida.
// A função app_mkt_expurgar (SECURITY DEFINER) cuida de todas as tabelas do canal e devolve quantas linhas apagou.
func (s *Service) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{Nome: "canais", Tabelas: []string{"mkt_avisos", "mkt_jobs", "mkt_log", "mkt_oauth_estados", "mkt_etiquetas_lotes"},
		Intervalo: time.Hour, Atraso: time.Minute,
		Regra:    "avisos e jobs concluídos com mais de RetencaoDias, atividade com o triplo, estados OAuth e etiquetas vencidos",
		Executar: s.expurgar}
}
