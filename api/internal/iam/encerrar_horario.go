package iam

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/jobs"
)

// «Encerrar sessões fora do horário» (YT-11): o funcionário com a opção ligada perde todas as sessões (refresh tokens
// revogados) quando sai da janela da grade. Três pontos aplicam a regra: a rotina abaixo (a cada minuto, mesmo sem uso),
// a requisição recusada por horário (Verify) e a renovação (Refresh). Sem a opção, a sessão continua e só as ações são recusadas.
// O Modo vendedor sem sinal não fala com o servidor: a sessão cai na primeira renovação ou requisição depois que o sinal volta,
// e o que ele guardou no aparelho continua guardado para enviar depois de entrar de novo.

const intervaloEncerramento = time.Minute

// encerrarSessoesDe revoga os refresh tokens vigentes dos usuários. Falha só vira log: a requisição já está sendo recusada.
func (s *Service) encerrarSessoesDe(ctx context.Context, uids []uuid.UUID) int64 {
	var n int64
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = statement_timestamp()
			WHERE user_id = ANY($1) AND (revoked_at IS NULL OR revoked_at > statement_timestamp())`, uids)
		n = tag.RowsAffected()
		if err != nil {
			return err
		}
		for _, uid := range uids { // quem perde a sessão leva junto os membros do grupo econômico dele
			if err := RevogarMembrosDaPessoa(ctx, tx, uid); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "horário de acesso: encerrar sessões", "err", err)
	}
	return n
}

// EncerrarForaDoHorario revoga as sessões de quem tem a opção ligada e está fora da janela agora. Devolve quantos tokens revogou.
func (s *Service) EncerrarForaDoHorario(ctx context.Context) (int64, error) {
	var fora []uuid.UUID
	agora := s.Now().In(s.loc)
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT user_id, horario_grade FROM funcionarios WHERE encerrar_fora_horario AND ativo AND deleted_at IS NULL AND user_id IS NOT NULL`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var uid uuid.UUID
			var g string
			if err := rows.Scan(&uid, &g); err != nil {
				return err
			}
			if !GradePermite(g, agora) {
				fora = append(fora, uid)
			}
		}
		return rows.Err()
	})
	if err != nil || len(fora) == 0 {
		return 0, err
	}
	return s.encerrarSessoesDe(ctx, fora), nil
}

// IniciarEncerramento roda EncerrarForaDoHorario a cada minuto até o contexto acabar. O canal fecha quando a rotina para.
func (s *Service) IniciarEncerramento(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "horário de acesso: encerramento", AtrasoInicial: intervaloEncerramento, Intervalo: intervaloEncerramento, ErroJaRegistrado: true},
		func(ctx context.Context) error {
			n, err := s.EncerrarForaDoHorario(ctx)
			if err != nil {
				slog.ErrorContext(ctx, "horário de acesso: rotina de encerramento", "err", err)
			} else if n > 0 {
				slog.InfoContext(ctx, "horário de acesso: sessões encerradas fora do horário", "tokens", n)
			}
			return err
		})
}
