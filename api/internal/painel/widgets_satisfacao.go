package painel

import (
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/satisfacao"
)

// NPS-01: o cartão «Satisfação (NPS)» do Painel lê os cartões do relatório «satisfacao» (os mesmos números), como os widgets de
// vendas fazem com o relatório de vendas. O vendedor que só vê as próprias vendas vê só as respostas das vendas dele.
func cartaoTexto(cs []relatorios.RelatorioCartao, rotulo string) string {
	for _, ct := range cs {
		if ct.Rotulo == rotulo {
			return ct.Valor
		}
	}
	return ""
}

func runKPINPS(s *Service, c *contexto) (any, error) {
	k := PainelKPI{Formato: "numero", Detalhe: "Sem respostas no período"}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		rodar := func(de, ate string) ([]relatorios.RelatorioCartao, error) {
			f := map[string]string{"de": de, "ate": ate}
			if v := c.vendedor(); v != "" {
				f["vendedor_id"] = v
			}
			out, err := s.rel.RodarEmTx(c.ctx, tx, "satisfacao", f, c.lojas, c.filtrar, "", false, 1)
			return out.Cartoes, err
		}
		atual, err := rodar(c.de, c.ate)
		if err != nil {
			return err
		}
		nps := cartaoTexto(atual, "NPS")
		if nps == "" {
			return nil
		}
		k.Valor = nps
		k.Detalhe = fmt.Sprintf("%s respostas · nota média %s", cartaoTexto(atual, "Respostas"), cartaoTexto(atual, "Nota média"))
		if n, _ := strconv.Atoi(cartaoTexto(atual, "Respostas")); n < satisfacao.AmostraMinima {
			k.Detalhe += " · poucas respostas"
		}
		if c.cmpDe != "" {
			anterior, err := rodar(c.cmpDe, c.cmpAte)
			if err != nil {
				return err
			}
			if a := cartaoTexto(anterior, "NPS"); a != "" {
				k.Detalhe += " · antes " + a // o NPS vai de -100 a 100: a variação em % não faz sentido, então não há seta
			}
		}
		return nil
	})
	return k, err
}
