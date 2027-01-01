package rotas

import (
	"context"
	"fmt"
	"nitrous/api/internal/aprovacao"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/planilha"
)

// ExportarOportunidades gera a planilha (xlsx ou csv) das oportunidades do filtro, com uma coluna por campo personalizado.
// Reaproveita ListarOportunidades (mesmas regras de carteira e de permissão) e a planilha comum.
func (s *Service) ExportarOportunidades(ctx context.Context, fl FiltroOportunidades, formato string, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	var extras []cadastros.CampoExtra
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		extras, err = cadastros.ExtrasDe(ctx, tx, "oportunidade")
		return err
	}); err != nil {
		return nil, "", err
	}
	header := []string{"Título", "Cliente", "Cidade", "Vendedor", "Etapa", "Valor", "Chance (%)", "Previsão", "Próxima ação", "Próxima ação em"}
	for _, d := range extras {
		header = append(header, d.Nome)
	}
	var linhas [][]string
	fl.Page, fl.PerPage = 1, 200
	for {
		pg, err := s.ListarOportunidades(ctx, fl)
		if err != nil {
			return nil, "", err
		}
		for _, o := range pg.Items {
			l := []string{o.Titulo, o.Cliente, o.Cidade, o.Vendedor, o.Etapa, o.Valor, fmt.Sprint(o.Probabilidade), dataCompletaBR(o.Previsao), o.ProximaAcao, dataCompletaBR(o.ProximaAcaoEm)}
			for _, d := range extras {
				l = append(l, cadastros.TextoExtra(d, o.CamposExtras[d.ID.String()]))
			}
			linhas = append(linhas, l)
		}
		if fl.Page*fl.PerPage >= pg.Total {
			break
		}
		if fl.Page >= 50 { // teto de 10 mil linhas: a planilha avisa na última linha que foi cortada
			linhas = append(linhas, append([]string{fmt.Sprintf("ATENÇÃO: exportação limitada às primeiras %d oportunidades; refine o filtro para ver o restante.", fl.Page*fl.PerPage)}, make([]string, len(header)-1)...))
			break
		}
		fl.Page++
	}
	// guarda único de exportação (PERM-18); a origem (PRINT-02) vai na aba «Origem» da planilha, como nas outras exportações
	origem, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "relatorios", Titulo: "Oportunidades", Cabecalho: header, Linhas: linhas, Motivo: ps.Motivo, Pedir: ps.Pedir})
	if err != nil || ps.Pedir {
		return nil, "", err
	}
	nome := "oportunidades-" + br.Hoje()
	if formato == "csv" {
		b, err := planilha.ToCSV(header, linhas)
		return b, nome + ".csv", err
	}
	b, err := planilha.XLSXComOrigem("Oportunidades", header, linhas, origem)
	return b, nome + ".xlsx", err
}

func dataCompletaBR(d *string) string {
	if d == nil || len(*d) != 10 {
		return ""
	}
	return (*d)[8:10] + "/" + (*d)[5:7] + "/" + (*d)[0:4]
}
