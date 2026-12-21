package marketing

import (
	"bytes"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

type DiaPrevisaoMarketing struct {
	Dia             string `json:"dia"`
	Envios          int    `json:"envios"`
	OutrasCampanhas int    `json:"outras_campanhas"`
}

type FiltrosPrevisaoMarketing struct {
	AgendadaPara string `query:"agendada_para" format:"date-time"`
	Prioritaria  bool   `query:"prioritaria"`
}

type demandaMarketing struct {
	Empresa, Campanha uuid.UUID
	Inicio            time.Time
	Prioritaria       bool
	Pendentes         int
}

func janelaMarketing(t time.Time) time.Time {
	t = t.In(br.Local())
	switch {
	case t.Hour() < 8:
		return time.Date(t.Year(), t.Month(), t.Day(), 8, 0, 0, 0, br.Local())
	case t.Hour() >= 20:
		return time.Date(t.Year(), t.Month(), t.Day()+1, 8, 0, 0, 0, br.Local())
	default:
		return t
	}
}

func (s *Service) PrevisaoCampanha(ctx context.Context, id uuid.UUID, f FiltrosPrevisaoMarketing) ([]DiaPrevisaoMarketing, error) {
	c, err := s.Campanha(ctx, id)
	if err != nil {
		return nil, err
	}
	p := authctx.Atual(ctx)
	agora := time.Now().In(br.Local())
	inicio := agora
	if c.AgendadaPara != nil && c.AgendadaPara.After(inicio) {
		inicio = c.AgendadaPara.In(br.Local())
	}
	if f.AgendadaPara != "" {
		data, err := time.Parse(time.RFC3339, f.AgendadaPara)
		if err != nil {
			return nil, apperr.InvalidMsg("Informe uma data e hora válidas.")
		}
		if data.After(agora) {
			inicio = data.In(br.Local())
		}
	}
	inicio = janelaMarketing(inicio)
	var pendentes int
	if c.IniciadaEm != nil {
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM mk_envios WHERE campanha_id=$1 AND situacao='fila'`, id).Scan(&pendentes)
		})
	} else {
		var funil ContagemPublicoMarketing
		funil, err = s.ContarPublico(ctx, c.CondicoesPublicoMarketing, httpapi.ListParams{PerPage: 1})
		pendentes = funil.ForaDoBloqueio
	}
	if err != nil {
		return nil, err
	}
	var usados, sistema int
	var ultima *uuid.UUID
	var demanda []demandaMarketing
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT coalesce(q.enviados_promocao,0),coalesce(q.enviados_sistema,0),q.ultima_empresa
			FROM (SELECT $1::text::date AS dia) d LEFT JOIN mk_cota_diaria q USING(dia)`, diaCota(agora)).Scan(&usados, &sistema, &ultima); err != nil {
			return err
		}
		var err error
		demanda, err = coletar[demandaMarketing](ctx, tx, `SELECT c.tenant_id,c.id,
			coalesce(c.iniciada_em,c.agendada_para,$2),c.prioritaria,
			CASE WHEN c.situacao='agendada' THEN c.publico_estimado ELSE
				(SELECT count(*) FROM mk_envios m WHERE m.campanha_id=c.id AND m.situacao='fila') END
			FROM mk_campanhas c WHERE c.id<>$1 AND c.situacao IN ('agendada','enviando')`, id, agora)
		return err
	})
	if err != nil {
		return nil, err
	}
	demanda = append(demanda, demandaMarketing{p.TenantID, id, inicio, f.Prioritaria && perms.Require(ctx, enviarPromocao) == nil, pendentes})
	out := make([]DiaPrevisaoMarketing, 0, 7)
	diaInicio := inicio.Format("2006-01-02")
	primeiro := janelaMarketing(agora)
	cotaPrimeiro := max(0, 300-max(30, sistema)-usados)
	if diaCota(primeiro) != diaCota(agora) {
		cotaPrimeiro = cotaPromocoes
		ultima = nil
	}
	// Dias sem nenhuma demanda são avançados de uma vez até a próxima data.
	for dia := primeiro; len(out) < 7; {
		data := dia.Format("2006-01-02")
		cota := cotaPromocoes
		if data == primeiro.Format("2006-01-02") {
			cota = cotaPrimeiro
		}
		fim := time.Date(dia.Year(), dia.Month(), dia.Day(), 20, 0, 0, 0, br.Local())
		prev := DiaPrevisaoMarketing{Dia: data}
		for range cota {
			i := proximaDemanda(demanda, ultima, fim)
			if i < 0 {
				break
			}
			empresa := demanda[i].Empresa
			ultima = &empresa
			demanda[i].Pendentes--
			if demanda[i].Campanha == id {
				prev.Envios++
			} else {
				prev.OutrasCampanhas++
			}
		}
		if data >= diaInicio {
			out = append(out, prev)
		}
		dia = janelaMarketing(fim)
		ultima = nil
		if data < diaInicio {
			proxima := inicio
			pendenteHoje := false
			for _, d := range demanda {
				if d.Pendentes == 0 {
					continue
				}
				t := janelaMarketing(d.Inicio)
				if !t.After(dia) {
					pendenteHoje = true
					break
				}
				if t.Before(proxima) {
					proxima = t
				}
			}
			if !pendenteHoje && proxima.After(dia) {
				dia = proxima
			}
		}
	}
	return out, nil
}

func proximaDemanda(xs []demandaMarketing, ultima *uuid.UUID, limite time.Time) int {
	res := -1
	for i, x := range xs {
		if x.Pendentes == 0 || !x.Inicio.Before(limite) {
			continue
		}
		if res == -1 || compararDemanda(x, xs[res], ultima) < 0 {
			res = i
		}
	}
	return res
}

func compararDemanda(a, b demandaMarketing, ultima *uuid.UUID) int {
	if ultima != nil {
		grupo := func(empresa uuid.UUID) int {
			if bytes.Compare(empresa[:], ultima[:]) <= 0 {
				return 1
			}
			return 0
		}
		if ga, gb := grupo(a.Empresa), grupo(b.Empresa); ga != gb {
			return ga - gb
		}
	}
	if cmp := bytes.Compare(a.Empresa[:], b.Empresa[:]); cmp != 0 {
		return cmp
	}
	if a.Prioritaria != b.Prioritaria {
		if a.Prioritaria {
			return -1
		}
		return 1
	}
	if cmp := a.Inicio.Compare(b.Inicio); cmp != 0 {
		return cmp
	}
	return slices.Compare(a.Campanha[:], b.Campanha[:])
}
