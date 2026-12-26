package painel

import (
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/marketing"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

func runROICampanhas(s *Service, c *contexto) (any, error) {
	k := PainelKPI{Formato: "percentual", Detalhe: "Sem investimento no período"}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		consultar := func(de, ate string) (marketing.LinhaRelatorioROI, error) {
			inicio := br.DataISOOu(de, time.Time{})
			fim := br.DataISOOu(ate, time.Time{})
			return marketing.ResumoCampanhasROI(c.ctx, tx, inicio, fim, c.lojas, c.filtrar)
		}
		atual, err := consultar(c.de, c.ate)
		if err != nil {
			return err
		}
		if atual.Parcial {
			k.Detalhe = "Custo parcial: sem acesso a todas as lojas"
			return nil
		}
		if atual.ROIPct == nil {
			return nil
		}
		k.Valor = *atual.ROIPct
		k.Detalhe = "R$ " + br.Moeda(atual.Investimento) + " investidos"
		if c.cmpDe != "" {
			anterior, err := consultar(c.cmpDe, c.cmpAte)
			if err != nil {
				return err
			}
			if anterior.ROIPct != nil {
				k.Anterior = *anterior.ROIPct
				a := num.DecOuZero(k.Valor)
				b := num.DecOuZero(k.Anterior)
				k.VariacaoPct = variacao(a, b)
			}
		}
		return nil
	})
	return k, err
}
