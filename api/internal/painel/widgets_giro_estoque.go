package painel

import (
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/relatorios"
)

// runCapitalParado (LX-14c) mostra o capital parado do relatório «Giro do estoque»: roda a mesma consulta dele
// (nas lojas do filtro do painel), então o número é o mesmo. O widget exige a permissão de custos.
func runCapitalParado(s *Service, c *contexto) (any, error) {
	var out PainelKPI
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		r, err := s.rel.RodarEmTx(c.ctx, tx, relatorios.RelatorioGiroEstoqueID, map[string]string{}, c.lojas, c.filtrar, "capital", true, 0)
		if err != nil {
			return err
		}
		out = PainelKPI{Formato: "dinheiro", Valor: "0.00"}
		if len(r.Cartoes) > 0 {
			out.Valor, out.Detalhe = r.Cartoes[0].Valor, r.Cartoes[0].Detalhe
		}
		return nil
	})
	return out, err
}
