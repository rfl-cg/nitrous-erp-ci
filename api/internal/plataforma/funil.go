package plataforma

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------- Funil de cadastro (CD-08) ----------

type EtapaFunil struct {
	Ordem       int     `json:"ordem"`
	Etapa       string  `json:"etapa"`
	Empresas    int     `json:"empresas"`
	PctInicio   float64 `json:"pct_do_inicio" doc:"Percentual em relação a quem criou a conta"`
	PctAnterior float64 `json:"pct_da_anterior" doc:"Percentual em relação à etapa anterior"`
}

type FunilCadastro struct {
	Dias       int          `json:"dias"`
	Desde      time.Time    `json:"desde"`
	Etapas     []EtapaFunil `json:"etapas"`
	MaiorQueda string       `json:"maior_queda" doc:"Etapa em que mais empresas desistem (vazio sem dados)"`
	Nota       string       `json:"nota"`
}

// Funil conta, entre as empresas criadas nos últimos `dias`, quantas chegaram a cada etapa (sempre depois de passar pelas anteriores).
func (s *Service) Funil(ctx context.Context, dias int) (FunilCadastro, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return FunilCadastro{}, err
	}
	if dias != 7 && dias != 90 {
		dias = 30
	}
	out := FunilCadastro{Dias: dias, Desde: s.Now().AddDate(0, 0, -dias), Etapas: []EtapaFunil{},
		Nota: "Cada etapa conta só as empresas que passaram por todas as anteriores. «Assinou» é a empresa que passou de teste a ativa; a cobrança efetiva depende da P-03."}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT ordem, etapa, empresas FROM app_console_funil($1)`, out.Desde)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e EtapaFunil
			if err := rows.Scan(&e.Ordem, &e.Etapa, &e.Empresas); err != nil {
				return err
			}
			out.Etapas = append(out.Etapas, e)
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	pior := 0
	for i := range out.Etapas {
		e := &out.Etapas[i]
		if base := out.Etapas[0].Empresas; base > 0 {
			e.PctInicio = arred1(float64(e.Empresas) * 100 / float64(base))
		}
		if i == 0 {
			e.PctAnterior = 100
			continue
		}
		if ant := out.Etapas[i-1].Empresas; ant > 0 {
			e.PctAnterior = arred1(float64(e.Empresas) * 100 / float64(ant))
			if perdeu := ant - e.Empresas; perdeu > pior {
				pior, out.MaiorQueda = perdeu, e.Etapa
			}
		}
	}
	s.auditarLeitura(ctx, d, "funil")
	return out, nil
}
