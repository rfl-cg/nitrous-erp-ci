package painel

import (
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/relatorios"
)

// CRM-G03: widget da previsão de vendas. Chama a mesma consulta do relatório «crm-previsao» (relatorios/crm_previsao.go),
// com o mesmo escopo: o vendedor comum vê só a própria previsão. Mês atual e 2 seguintes, somando os vendedores.

var mesesAbrev = [...]string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}

// rotuloMes transforma «2026-12» em «dez/2026».
func rotuloMes(m string) string {
	if len(m) != 7 {
		return m
	}
	n := int(m[5]-'0')*10 + int(m[6]-'0')
	if n < 1 || n > 12 {
		return m
	}
	return mesesAbrev[n-1] + "/" + m[:4]
}

// runCRMPrevisao: por mês, o vendido mais o valor ponderado das oportunidades, contra a meta.
func runCRMPrevisao(s *Service, c *contexto) (any, error) {
	out := PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}}
	err := s.rodarCRM(c, "", "", func(tx pgx.Tx, f relatorios.FiltroCRM) error {
		linhas, res, err := relatorios.PrevisaoCRM(c.ctx, tx, relatorios.FiltroPrevisao{FiltroCRM: f, PorMes: true})
		if err != nil {
			return err
		}
		for _, l := range linhas {
			sec := "ponderado " + l.Ponderado
			if l.PctMeta != "" {
				sec = l.PctMeta + "% da meta de " + l.Meta
			}
			out.Itens = append(out.Itens, PainelItemRanking{ID: l.Mes, Rotulo: rotuloMes(l.Mes), Valor: l.Projetado, Secundario: sec})
		}
		out.Total = res.Projetado
		return nil
	})
	return out, err
}
