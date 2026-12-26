package marketing

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"nitrous/api/internal/platform/perms"
)

type TotaisEnviosMarketing struct {
	Publico      int `json:"publico"`
	Enviados     int `json:"enviados"`
	Entregues    int `json:"entregues"`
	Abertos      int `json:"abertos"`
	Cliques      int `json:"cliques"`
	Descadastros int `json:"descadastros"`
}

type ResumoPromocoesMarketing struct {
	TotaisEnviosMarketing
	EnviosHoje     int        `json:"envios_hoje"`
	LimiteDiario   int        `json:"limite_diario"`
	ReservaSistema int        `json:"reserva_sistema"`
	NaFila         int        `json:"na_fila"`
	PausaAte       *time.Time `json:"pausa_ate,omitempty"`
	PausaMotivo    string     `json:"pausa_motivo,omitempty"`
}

const totaisMarketingSQL = `count(*),count(enviado_em),count(*) FILTER(WHERE m.situacao='entregue'),
	count(aberto_em),count(clicado_em),count(descadastrado_em)`

func (s *Service) ResumoPromocoes(ctx context.Context) (out ResumoPromocoesMarketing, err error) {
	if err = perms.Require(ctx, verPublico+"|"+enviarPromocao); err != nil {
		return
	}
	out.LimiteDiario, out.ReservaSistema = 300, 30
	dia := diaCota(time.Now())
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var ate pgtype.Timestamptz
		err := tx.QueryRow(ctx, `SELECT
			coalesce((SELECT enviados_promocao+enviados_sistema FROM mk_cota_diaria WHERE dia=$1::text::date),0),
			p.pausa_ate, coalesce(p.pausa_motivo,'')
			FROM (SELECT 1) base LEFT JOIN LATERAL (
				SELECT pausa_ate,pausa_motivo FROM mk_cota_diaria WHERE pausa_ate>now()
				ORDER BY pausa_ate DESC,dia DESC LIMIT 1
			) p ON true`, dia).Scan(&out.EnviosHoje, &ate, &out.PausaMotivo)
		if ate.Valid && ate.InfinityModifier == pgtype.Finite {
			out.PausaAte = &ate.Time
		}
		return err
	})
	if err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		t := &out.TotaisEnviosMarketing
		if err := tx.QueryRow(ctx, `SELECT `+totaisMarketingSQL+` FROM mk_envios m JOIN mk_campanhas c ON c.id=m.campanha_id
			WHERE m.enviado_em >= now()-interval '30 days' AND (NOT $1 OR c.loja_id=ANY($2))`, restrito, lojas).
			Scan(&t.Publico, &t.Enviados, &t.Entregues, &t.Abertos, &t.Cliques, &t.Descadastros); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM mk_envios m JOIN mk_campanhas c ON c.id=m.campanha_id
			WHERE m.situacao='fila' AND c.situacao IN ('agendada','enviando','pausada') AND (NOT $1 OR c.loja_id=ANY($2))`, restrito, lojas).Scan(&out.NaFila)
	})
	return
}

func totaisDasCampanhas(ctx context.Context, tx pgx.Tx, campanhas []CampanhaMarketing) error {
	if len(campanhas) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(campanhas))
	for _, c := range campanhas {
		ids = append(ids, c.ID)
	}
	rows, err := tx.Query(ctx, `SELECT campanha_id,`+totaisMarketingSQL+` FROM mk_envios m WHERE campanha_id=ANY($1) GROUP BY campanha_id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	dados := make(map[uuid.UUID]TotaisEnviosMarketing, len(ids))
	for rows.Next() {
		var id uuid.UUID
		var t TotaisEnviosMarketing
		if err := rows.Scan(&id, &t.Publico, &t.Enviados, &t.Entregues, &t.Abertos, &t.Cliques, &t.Descadastros); err != nil {
			return err
		}
		dados[id] = t
	}
	for i := range campanhas {
		campanhas[i].Totais = dados[campanhas[i].ID]
	}
	return rows.Err()
}
