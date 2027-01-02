package plataforma

// SAAS-08: o que os cupons renderam, com o que a cobrança já registrou. Desconto do mês é o das faturas da competência; receita por cupom e
// por parceiro é o que as empresas com o benefício pagaram desde o início dele; «contrataram depois» é quem, terminado o benefício, pagou.

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/httpapi"
)

// ResultadoCupom é o pago pelas empresas de um cupom ou de um parceiro.
type ResultadoCupom struct {
	Nome     string `json:"nome"`
	Empresas int    `json:"empresas"`
	Receita  string `json:"receita"`
}

// ResultadoCupons são os números dos cupons ligados à cobrança.
type ResultadoCupons struct {
	DescontoMes          string           `json:"desconto_mes,omitempty" doc:"Ausente: nenhum desconto de cupom no mês"`
	BeneficiosEncerrados int              `json:"beneficios_encerrados" doc:"Empresas cujo benefício já terminou"`
	ContratouDepois      int              `json:"contratou_depois" doc:"Das encerradas, as que pagaram depois"`
	PorCupom             []ResultadoCupom `json:"por_cupom"`
	PorParceiro          []ResultadoCupom `json:"por_parceiro"`
}

// ResultadoDosCupons calcula o desempenho dos cupons.
func (s *Service) ResultadoDosCupons(ctx context.Context) (ResultadoCupons, error) {
	o := ResultadoCupons{PorCupom: []ResultadoCupom{}, PorParceiro: []ResultadoCupom{}}
	d, err := s.Dono(ctx)
	if err != nil {
		return o, err
	}
	hoje := s.hojeBrasilia()
	mes := inicioDoMes(hoje)
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var desconto *decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT sum(desconto) FROM plataforma_faturas
				WHERE cupom_id IS NOT NULL AND estado <> 'cancelada' AND competencia BETWEEN $1 AND $2`, mes, mes.AddDate(0, 1, -1)).Scan(&desconto); err != nil {
			return err
		}
		if desconto != nil && desconto.IsPositive() {
			o.DescontoMes = dinheiroTexto(*desconto)
		}
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT u.empresa_id)::int,
				count(DISTINCT u.empresa_id) FILTER (WHERE EXISTS (SELECT 1 FROM plataforma_faturas f
					WHERE f.empresa_id = u.empresa_id AND f.estado = 'paga' AND f.competencia >= u.fim))::int
			FROM plataforma_cupom_usos u WHERE u.retirado_em IS NULL AND u.fim IS NOT NULL AND u.fim < $1`, hoje).
			Scan(&o.BeneficiosEncerrados, &o.ContratouDepois); err != nil {
			return err
		}
		for _, g := range []struct {
			nome string
			out  *[]ResultadoCupom
		}{{"c.codigo", &o.PorCupom}, {"c.parceiro", &o.PorParceiro}} {
			// cada empresa entra uma vez por grupo, mesmo com dois usos
			rows, err := tx.Query(ctx, `WITH u AS (SELECT `+g.nome+` AS nome, u.empresa_id, min(u.inicio) AS inicio
					FROM plataforma_cupom_usos u JOIN plataforma_cupons c ON c.id = u.cupom_id
					WHERE u.retirado_em IS NULL AND coalesce(`+g.nome+`, '') <> '' GROUP BY 1, 2)
				SELECT u.nome, count(*)::int, coalesce(sum(p.total), 0)::numeric(12,2)::text FROM u
				LEFT JOIN LATERAL (SELECT sum(f.valor - f.estornado) AS total FROM plataforma_faturas f
					WHERE f.empresa_id = u.empresa_id AND f.estado IN ('paga', 'estornada') AND f.competencia >= u.inicio) p ON true
				GROUP BY u.nome ORDER BY coalesce(sum(p.total), 0) DESC, count(*) DESC, u.nome LIMIT 8`) // x:ok sql: coluna constante
			if err != nil {
				return err
			}
			l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ResultadoCupom])
			if err != nil {
				return err
			}
			if len(l) > 0 {
				*g.out = l
			}
		}
		return nil
	})
	if err == nil {
		s.auditarLeitura(ctx, d, "cupons-resultado")
	}
	return o, err
}

// registrarResultadoCupons é chamado por registrarCupons.
func (s *Service) registrarResultadoCupons(api huma.API) {
	huma.Register(api, opDono("plataforma-cupons-resultado", http.MethodGet, "/cupons/resultado", "SAAS-08: desconto do mês e receita por cupom e parceiro"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body ResultadoCupons }, error) {
			r, err := s.ResultadoDosCupons(ctx)
			return &struct{ Body ResultadoCupons }{r}, httpapi.Err(ctx, err)
		})
}
