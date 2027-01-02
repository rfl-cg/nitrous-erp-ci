package plataforma

// SAAS-08: do plano ao pagamento, entre as empresas criadas no período. Cada etapa conta só quem passou pelas anteriores.

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Service) funilCobranca(ctx context.Context, tx pgx.Tx, desde time.Time) ([]EtapaFunil, error) {
	var criadas, escolheu, fatura, pagou int
	err := tx.QueryRow(ctx, `WITH c AS (
			SELECT t.id,
				EXISTS (SELECT 1 FROM plataforma_assinaturas a WHERE a.empresa_id = t.id) AS a,
				EXISTS (SELECT 1 FROM plataforma_faturas f WHERE f.empresa_id = t.id AND f.estado NOT IN ('cancelada', 'isenta')) AS f,
				EXISTS (SELECT 1 FROM plataforma_faturas f WHERE f.empresa_id = t.id AND f.estado IN ('paga', 'estornada')) AS p
			FROM app_console_tenants() t WHERE t.created_at >= $1)
		SELECT count(*)::int, count(*) FILTER (WHERE a)::int, count(*) FILTER (WHERE a AND f)::int, count(*) FILTER (WHERE a AND f AND p)::int FROM c`, desde).
		Scan(&criadas, &escolheu, &fatura, &pagou)
	if err != nil {
		return nil, err
	}
	return []EtapaFunil{{Ordem: 1, Etapa: "Criou a conta", Empresas: criadas}, {Ordem: 2, Etapa: "Escolheu o plano", Empresas: escolheu},
		{Ordem: 3, Etapa: "Recebeu a primeira fatura", Empresas: fatura}, {Ordem: 4, Etapa: "Pagou", Empresas: pagou}}, nil
}

// percentuais preenche a proporção de cada etapa sobre o início e sobre a anterior; devolve a etapa em que mais empresas param.
func percentuais(etapas []EtapaFunil) (maiorQueda string) {
	pior := 0
	for i := range etapas {
		e := &etapas[i]
		if base := etapas[0].Empresas; base > 0 {
			e.PctInicio = arred1(float64(e.Empresas) * 100 / float64(base))
		}
		if i == 0 {
			e.PctAnterior = 100
			continue
		}
		if ant := etapas[i-1].Empresas; ant > 0 {
			e.PctAnterior = arred1(float64(e.Empresas) * 100 / float64(ant))
			if perdeu := ant - e.Empresas; perdeu > pior {
				pior, maiorQueda = perdeu, e.Etapa
			}
		}
	}
	return maiorQueda
}
