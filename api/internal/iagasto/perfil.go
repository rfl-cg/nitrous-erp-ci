package iagasto

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"time"
)

type UsoPessoalIA struct {
	Dia     int64  `json:"dia_microusd"`
	Mes     int64  `json:"mes_microusd"`
	TetoDia *int64 `json:"teto_dia,omitempty"`
	TetoMes *int64 `json:"teto_mes,omitempty"`
}

func tetoIA(l acesso.LimiteEfetivo) *int64 {
	v := l.Livre
	if v == nil || l.Teto != nil && l.Teto.LessThan(*v) {
		v = l.Teto
	}
	if v == nil {
		return nil
	}
	n := v.IntPart()
	return &n
}
func (u UsoPessoalIA) excede(est int64) bool {
	return u.TetoDia != nil && est > *u.TetoDia-u.Dia || u.TetoMes != nil && est > *u.TetoMes-u.Mes
}
func usoPerfil(ctx context.Context, tx pgx.Tx, dia string, p authctx.Principal, est int64) (UsoPessoalIA, []uuid.UUID, error) {
	var u UsoPessoalIA
	ids := []uuid.UUID{}
	f := acesso.PerfilIADe(ctx)
	if f != nil {
		ls, err := acesso.ResolverLimitesDaPessoa(ctx, tx, p.TenantID, p.DonoID(), p.LojaID, []string{"ia.gasto_dia", "ia.gasto_mes"}, time.Now())
		if err != nil {
			return u, nil, err
		}
		u.TetoDia = tetoIA(ls["ia.gasto_dia"])
		u.TetoMes = tetoIA(ls["ia.gasto_mes"])
		if est > 0 {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ia_gasto:' || app_tenant()::text || ':' || $1::text, 0))`, dia[:7]); err != nil {
				return u, nil, err
			}
		}
	}
	soma := func(g *uuid.UUID, v *UsoPessoalIA) error {
		return tx.QueryRow(ctx, `SELECT coalesce(sum(custo_microusd) FILTER(WHERE dia=$1::date),0)::bigint,coalesce(sum(custo_microusd),0)::bigint FROM ia_gastos WHERE dia>=date_trunc('month',$1::date)::date AND dia<(date_trunc('month',$1::date)+interval '1 month')::date AND (estado='liquidado' OR created_at>now()-make_interval(secs=>$2)) AND CASE WHEN $3::uuid IS NULL THEN usuario_id=$4 ELSE grupos @> ARRAY[$3::uuid] END`, dia, validadeReserva.Seconds(), g, p.DonoID()).Scan(&v.Dia, &v.Mes)
	}
	if f != nil && est > 0 {
		for _, g := range f.Grupos {
			ids = append(ids, g.ID)
			v := UsoPessoalIA{TetoDia: g.Dia, TetoMes: g.Mes}
			if err := soma(&g.ID, &v); err != nil {
				return u, nil, err
			}
			if v.excede(est) {
				return u, nil, apperr.ConflictCode("teto_ia_grupo", "O limite de IA do grupo acabou.")
			}
		}
	}
	if err := soma(nil, &u); err != nil {
		return u, nil, err
	}
	if est > 0 && u.excede(est) {
		return u, nil, apperr.ConflictCode("teto_ia_pessoa", "Você chegou ao seu limite de IA.")
	}
	return u, ids, nil
}
func (l *Ledger) MeuUso(ctx context.Context) (UsoPessoalIA, error) {
	var u UsoPessoalIA
	err := l.db.Tx(ctx, func(tx pgx.Tx) error {
		var dia string
		if err := tx.QueryRow(ctx, `SELECT `+sqlDia+`::text`).Scan(&dia); err != nil {
			return err
		}
		var err error
		u, _, err = usoPerfil(ctx, tx, dia, authctx.Atual(ctx), 0)
		return err
	})
	return u, err
}
