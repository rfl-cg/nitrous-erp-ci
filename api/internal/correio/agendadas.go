package correio

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
)

const (
	loteAgendadas   = 20
	envioAbandonado = 10 * time.Minute // «enviando» há mais que isto: o processo caiu no meio
)

// IniciarAgendadas envia, a cada minuto, o que chegou na hora.
func (s *Service) IniciarAgendadas(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: e-mails agendados", AtrasoInicial: time.Minute, Intervalo: time.Minute}, s.EnviarAgendadas)
}

// EnviarAgendadas é uma rodada. Cada mensagem sai uma vez: a troca de «agendada» para «enviando» só vence em um processo. Com o
// envio desligado, as agendadas esperam. O envio que ficou pela metade vira «incerto» e não é repetido.
func (s *Service) EnviarAgendadas(ctx context.Context) error {
	agora := s.relogio()
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE plataforma_correio_mensagens SET estado_envio = $1, erro_envio = $2
			WHERE estado_envio = $3 AND coalesce(agendada_para, recebida_em) < $4`, EnvioIncerta, erroIncerto, EnvioEnviando, agora.Add(-envioAbandonado))
		return err
	})
	if err != nil || !s.EnvioLigado() {
		return err
	}
	// uma de cada vez: uma falha no meio não deixa como «enviando» o que nem saiu da fila
	for range loteAgendadas {
		var id uuid.UUID
		var achou bool
		err := s.db.SysTx(ctx, func(tx pgx.Tx) (err error) {
			// agendada_para passa a ser a hora em que saiu da fila: é dela que conta o «pela metade»
			achou, err = db.Opcional(tx.QueryRow(ctx, `UPDATE plataforma_correio_mensagens SET estado_envio = $1, agendada_para = $2 WHERE id = (
				SELECT id FROM plataforma_correio_mensagens WHERE estado_envio = $3 AND agendada_para <= $2 ORDER BY agendada_para LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING id`, EnvioEnviando, agora, EnvioAgendada), &id)
			return err
		})
		if err != nil || !achou {
			return err
		}
		if _, err := s.entregar(ctx, id); err != nil {
			return err
		}
	}
	return nil
}
