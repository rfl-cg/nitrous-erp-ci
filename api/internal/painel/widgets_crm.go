package painel

import (
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/rotas"
)

// CRM-G09: widgets do funil de oportunidades. Chamam as mesmas consultas dos relatórios «crm-*» (relatorios/crm_funil.go),
// com a mesma regra de visão: o vendedor comum vê só o que é dele; as lojas são as do painel.

// rodarCRM abre a transação, resolve o escopo do vendedor e chama fn com o filtro pronto.
func (s *Service) rodarCRM(c *contexto, de, ate string, fn func(tx pgx.Tx, f relatorios.FiltroCRM) error) error {
	f := relatorios.FiltroCRM{De: de, Ate: ate, Lojas: c.lojas, FiltrarLojas: c.filtrar}
	return s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		own, err := rotas.EscopoVendedorCRM(c.ctx, tx)
		if err != nil {
			return err
		}
		f.Vendedor = own
		return fn(tx, f)
	})
}

// runCRMPipeline: o que está em aberto hoje, por etapa ou por vendedor.
func runCRMPipeline(s *Service, c *contexto) (any, error) {
	out := PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}}
	err := s.rodarCRM(c, "", "", func(tx pgx.Tx, f relatorios.FiltroCRM) error {
		linhas, err := relatorios.PipelineCRM(c.ctx, tx, f, c.opt("agrupar", "etapa") == "vendedor")
		if err != nil {
			return err
		}
		total := decimal.Zero
		for _, l := range linhas {
			total = total.Add(num.DecOuZero(l.Valor))
			out.Itens = append(out.Itens, PainelItemRanking{ID: l.ID, Rotulo: l.Grupo, Valor: l.Valor, Secundario: pluralOport(l.Qtd)})
		}
		out.Total = s2(total)
		return nil
	})
	return out, err
}

// runCRMFunil: quantas oportunidades criadas no período passaram por cada etapa.
func runCRMFunil(s *Service, c *contexto) (any, error) {
	out := PainelRanking{Formato: "numero", Itens: []PainelItemRanking{}}
	err := s.rodarCRM(c, c.de, c.ate, func(tx pgx.Tx, f relatorios.FiltroCRM) error {
		etapas, res, err := relatorios.FunilCRM(c.ctx, tx, f)
		if err != nil {
			return err
		}
		ant := map[string]string{}
		if c.cmpDe != "" {
			a, _, err := relatorios.FunilCRM(c.ctx, tx, relatorios.FiltroCRM{De: c.cmpDe, Ate: c.cmpAte, Vendedor: f.Vendedor, Lojas: f.Lojas, FiltrarLojas: f.FiltrarLojas})
			if err != nil {
				return err
			}
			for _, e := range a {
				ant[e.ID] = strconv.Itoa(e.Entraram)
			}
		}
		for _, e := range etapas {
			if e.Tipo == "perdida" {
				continue
			}
			it := PainelItemRanking{ID: e.ID, Rotulo: e.Nome, Valor: strconv.Itoa(e.Entraram)}
			if e.PctTotal != "" {
				it.Secundario = e.PctTotal + "% das criadas"
			}
			if c.cmpDe != "" {
				it.Anterior = ant[e.ID]
				if it.Anterior == "" {
					it.Anterior = "0"
				}
			}
			out.Itens = append(out.Itens, it)
		}
		out.Total = strconv.Itoa(res.Criadas)
		return nil
	})
	return out, err
}

// runCRMPerdas: motivos das oportunidades perdidas no período.
func runCRMPerdas(s *Service, c *contexto) (any, error) {
	out := PainelRanking{Formato: "numero", Itens: []PainelItemRanking{}}
	err := s.rodarCRM(c, c.de, c.ate, func(tx pgx.Tx, f relatorios.FiltroCRM) error {
		linhas, res, err := relatorios.GanhoPerdaCRM(c.ctx, tx, f)
		if err != nil {
			return err
		}
		ant := map[string]string{}
		if c.cmpDe != "" {
			a, _, err := relatorios.GanhoPerdaCRM(c.ctx, tx, relatorios.FiltroCRM{De: c.cmpDe, Ate: c.cmpAte, Vendedor: f.Vendedor, Lojas: f.Lojas, FiltrarLojas: f.FiltrarLojas})
			if err != nil {
				return err
			}
			for _, l := range a {
				if l.Resultado == "perdida" {
					ant[l.Motivo] = strconv.Itoa(l.Qtd)
				}
			}
		}
		for _, l := range linhas {
			if l.Resultado != "perdida" {
				continue
			}
			it := PainelItemRanking{Rotulo: l.Motivo, Valor: strconv.Itoa(l.Qtd), Secundario: l.Pct + "% das perdas"}
			if c.cmpDe != "" {
				it.Anterior = ant[l.Motivo]
				if it.Anterior == "" {
					it.Anterior = "0"
				}
			}
			out.Itens = append(out.Itens, it)
		}
		out.Total = strconv.Itoa(res.Perdidas)
		return nil
	})
	return out, err
}

func pluralOport(n int) string {
	if n == 1 {
		return "1 oportunidade"
	}
	return strconv.Itoa(n) + " oportunidades"
}
