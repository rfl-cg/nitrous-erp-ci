package painel

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/relatorios"
)

// Tabela entrega o layout de um usuário do Painel como tabela (widget, item, valor), para o e-mail agendado e a exportação. Usa o mesmo
// Dados da tela, então as permissões, as lojas e o custo oculto valem igual. Só os formatos que cabem numa tabela entram: números
// (kpi), séries e rankings; os widgets sem permissão ficam de fora. layout vazio (uuid.Nil) = o layout padrão do dono. O layout é do dono (quem agendou);
// os dados são os de quem está no contexto (quem recebe).
func (s *Service) Tabela(ctx context.Context, layout, dono uuid.UUID, de, ate string) (relatorios.Tabela, error) {
	p, err := usuario(ctx)
	if err != nil {
		return relatorios.Tabela{}, err
	}
	if dono == uuid.Nil {
		dono = p.UserID
	}
	var l PainelLayout
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		if layout != uuid.Nil {
			l, e = s.obter(ctx, tx, layout, dono)
			return e
		}
		rows, e := tx.Query(ctx, `SELECT `+colunasLayout+` FROM painel_layouts WHERE user_id = $1 ORDER BY padrao DESC, created_at, id LIMIT 1`, dono)
		if e != nil {
			return e
		}
		l, e = pgx.CollectOneRow(rows, lerLayout)
		if e == pgx.ErrNoRows {
			return apperr.NotFound("Layout do painel")
		}
		return e
	})
	if err != nil {
		return relatorios.Tabela{}, err
	}
	pedidos := make([]PainelWidgetPedido, 0, len(l.Itens))
	for _, it := range l.Itens {
		pedidos = append(pedidos, PainelWidgetPedido{UID: it.UID, Tipo: it.Tipo, Opcoes: it.Opcoes})
	}
	res, err := s.Dados(ctx, PainelDadosEntrada{De: de, Ate: ate, Widgets: pedidos})
	if err != nil {
		return relatorios.Tabela{}, err
	}
	var linhas [][]string
	for _, it := range l.Itens {
		r, ok := res[it.UID]
		d := porTipo[it.Tipo]
		if !ok || d == nil || r.Status != "ok" {
			continue
		}
		linhas = append(linhas, linhasDoWidget(d.Nome, r.Dados)...)
	}
	periodo := ""
	if de != "" && ate != "" {
		periodo = br.DataBR(de) + " a " + br.DataBR(ate)
	}
	return relatorios.Tabela{Titulo: "Painel · " + l.Nome, Aba: "Painel", Arquivo: "painel-" + br.Hoje(), Cabecalho: []string{"Widget", "Item", "Valor"}, Linhas: linhas, Periodo: periodo}, nil
}

func linhasDoWidget(nome string, dados any) [][]string {
	switch d := dados.(type) {
	case PainelKPI:
		return [][]string{{nome, "Total", formatado(d.Formato, d.Valor)}}
	case PainelSerie:
		out := make([][]string, 0, len(d.Pontos))
		for _, pt := range d.Pontos {
			out = append(out, []string{nome, pt.Rotulo, formatado(d.Formato, pt.Valor)})
		}
		return out
	case PainelRanking:
		out := make([][]string, 0, len(d.Itens))
		for _, it := range d.Itens {
			out = append(out, []string{nome, it.Rotulo, formatado(d.Formato, it.Valor)})
		}
		return out
	}
	return nil
}

// formatado escreve o valor do widget como a tela: dinheiro com R$ e vírgula, percentual com %.
func formatado(formato, v string) string {
	switch formato {
	case "dinheiro":
		return "R$ " + br.Moeda(v)
	case "percentual":
		return br.Virgula(v) + "%"
	}
	return br.Virgula(v)
}
