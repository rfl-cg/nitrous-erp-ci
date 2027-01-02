package rotas

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/retencao"
)

// Retenção (LGPD): o ponto do check-in (latitude, longitude e precisão) e a foto da fachada ficam por 12 meses. Depois a rotina
// apaga só isso; a visita (dia, cliente, resultado, distância) continua no histórico. Nunca houve trajeto para apagar.
const (
	retencaoMeses   = 12
	intervaloRotina = 6 * time.Hour
)

// RotinaRetencao é a rotina dos pontos de check-in no registro único (platform/retencao): a primeira rodada sai pouco depois da
// subida e as seguintes, a cada 6 horas.
func (s *Service) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{
		Nome: "rotas-visitas", Tabelas: []string{"visitas"}, Intervalo: intervaloRotina, Atraso: time.Minute,
		Regra: "ponto de check-in (latitude, longitude, precisão) e foto da fachada com mais de 12 meses; a visita permanece no histórico",
		Executar: func(ctx context.Context) (int64, error) {
			n, err := s.Purgar(ctx)
			return int64(n), err
		},
	}
}

// Purgar apaga os pontos de check-in com mais de 12 meses, empresa por empresa (sob RLS). Devolve quantas visitas perderam o ponto.
func (s *Service) Purgar(ctx context.Context) (int, error) {
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id FROM visitas WHERE ponto_guardado AND checkin_em < now() - interval '12 months'`)
	if err != nil {
		return 0, err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	total := 0
	var primeiro error
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Rotas de visita (retenção)", Tipo: "sistema", Canal: "agendador", TodasLojas: true, Perms: []string{PermEditar}})
		// 1) as fotos: o arquivo sai primeiro; a chave só é apagada do banco quando o arquivo foi (ou já não existe)
		var fotos []string
		if err := s.db.Tx(c, func(tx pgx.Tx) error {
			r, err := tx.Query(c, `SELECT foto_key FROM visitas WHERE foto_key IS NOT NULL AND checkin_em < now() - interval '12 months'`)
			if err != nil {
				return err
			}
			fotos, err = pgx.CollectRows(r, pgx.RowTo[string])
			return err
		}); err != nil {
			slog.ErrorContext(ctx, "rotas de visita: retenção da empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
			continue
		}
		apagadas := []string{}
		for _, k := range fotos {
			if s.st == nil {
				break
			}
			if err := s.st.Delete(c, k); err != nil {
				slog.WarnContext(ctx, "rotas de visita: foto não excluída (tenta novamente na próxima rodada)", "key", k, "err", err)
				continue
			}
			apagadas = append(apagadas, k)
		}
		// 2) o ponto sempre sai; a chave da foto só das que o arquivo já saiu (as outras mantêm o marcador para a próxima rodada)
		n := 0
		err := s.db.Tx(c, func(tx pgx.Tx) error {
			tag, err := tx.Exec(c, `UPDATE visitas SET lat = NULL, lng = NULL, precisao_m = NULL, ponto_apagado_em = now(),
				ponto_guardado = (foto_key IS NOT NULL AND NOT foto_key = ANY($1)),
				foto_key = CASE WHEN foto_key = ANY($1) THEN NULL ELSE foto_key END
				WHERE (ponto_guardado OR foto_key IS NOT NULL) AND checkin_em < now() - interval '12 months'`, apagadas)
			n = int(tag.RowsAffected())
			return err
		})
		if err != nil {
			slog.ErrorContext(ctx, "rotas de visita: retenção da empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
			continue
		}
		total += n
	}
	return total, primeiro
}
