package relatorios

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/satisfacao"
)

// NPS-01: respostas da pesquisa de satisfação pós-venda, com a nota média, o NPS e a taxa de resposta nos cartões e as quebras por
// mês, loja e vendedor em abas. Os números vêm de satisfacao.Resumo e satisfacao.Agrupar (os mesmos do Painel e do MCP).
func relatorioSatisfacao() *Def {
	return &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarSatisfacao,
		Info: RelatorioInfo{ID: "satisfacao", Grupo: GrupoVendas, Titulo: "Satisfação (NPS)", Descricao: "Respostas da pesquisa pós-venda: nota média e NPS por período, loja e vendedor, com o comentário de cada cliente.",
			OrdemPadrao: "data", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{{"de", "Respondida de", TipoData, nil}, {"ate", "Respondida até", TipoData, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil}}),
			Colunas: colunasDe([]colunaDef{
				{"data", "Data", TipoData, "data", true, false}, {"nota", "Nota", TipoNumero, "nota", true, false}, {"faixa", "Faixa", TipoSelo, "faixa", true, false},
				{"cliente", "Cliente", TipoTexto, "lower(cliente)", true, false}, {"comentario", "Comentário", TipoTexto, "lower(comentario)", true, false},
				{"numero", "Venda", TipoNumero, "numero", false, false}, {"loja", "Loja", TipoTexto, "loja", false, false}, {"vendedor", "Vendedor", TipoTexto, "lower(vendedor)", false, false},
			})}}
}

func colunasQuebra(rotulo string) []RelatorioColuna {
	return colunasDe([]colunaDef{
		{"rotulo", rotulo, TipoTexto, "", true, false}, {"respostas", "Respostas", TipoNumero, "", true, false}, {"media", "Nota média", TipoNumero, "", true, false},
		{"nps", "NPS", TipoNumero, "", true, false}, {"promotores", "Promotores", TipoNumero, "", true, false}, {"neutros", "Neutros", TipoNumero, "", true, false},
		{"detratores", "Detratores", TipoNumero, "", true, false}, {"taxa", "Taxa de resposta (%)", TipoNumero, "", true, false},
	})
}

func linhasQuebra(gs []satisfacao.GrupoSatisfacao) []map[string]string {
	out := make([]map[string]string, 0, len(gs))
	for _, g := range gs {
		out = append(out, map[string]string{"rotulo": g.Rotulo, "respostas": fmt.Sprint(g.Respostas), "media": g.Media, "nps": g.NPS, "promotores": fmt.Sprint(g.Promotores),
			"neutros": fmt.Sprint(g.Neutros), "detratores": fmt.Sprint(g.Detratores), "taxa": g.TaxaResposta})
	}
	return out
}

func rodarSatisfacao(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	f := satisfacao.Filtro{De: c.F["de"], Ate: c.F["ate"], Lojas: c.Lojas, FiltrarLojas: c.LojasFiltrar}
	b := &db.Condicoes{}
	b.Raw("p.estado = 'respondida'")
	b.Add("(p.respondida_em AT TIME ZONE 'America/Sao_Paulo')::date >= coalesce(nullif(?, '')::date, '-infinity')", f.De)
	b.Add("(p.respondida_em AT TIME ZONE 'America/Sao_Paulo')::date <= coalesce(nullif(?, '')::date, 'infinity')", f.Ate)
	if c.LojasFiltrar {
		b.Add("p.loja_id = ANY(?::uuid[])", c.Lojas)
	}
	escopo, err := satisfacao.EscopoVendedor(ctx, tx)
	if err != nil {
		return out, err
	}
	if escopo != "" {
		c.F["vendedor_id"] = escopo // sem «todos os vendedores»: só as vendas do próprio vendedor, mesmo que o filtro peça outro
	}
	if v := c.F["vendedor_id"]; v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return out, fmt.Errorf("vendedor_id inválido")
		}
		if escopo == "" {
			if err := confere(ctx, tx, id, "vendedor_id"); err != nil {
				return out, err
			}
		}
		b.Add("p.vendedor_id = ?", v)
		f.Vendedor = v
	}
	base := `WITH r AS (SELECT p.id, (p.respondida_em AT TIME ZONE 'America/Sao_Paulo')::date::text data, p.nota::int nota,
		CASE WHEN p.nota >= 9 THEN 'Promotor' WHEN p.nota >= 7 THEN 'Neutro' ELSE 'Detrator' END faixa,
		coalesce(nullif(cl.razao_social, ''), cl.nome, '') cliente, p.comentario, coalesce(pe.numero_venda, 0) numero, l.nome loja, coalesce(fu.nome, '') vendedor
		FROM pesquisas_satisfacao p JOIN pedidos pe ON pe.id = p.pedido_id JOIN lojas l ON l.id = p.loja_id
		LEFT JOIN pessoas cl ON cl.id = p.cliente_id LEFT JOIN funcionarios fu ON fu.id = p.vendedor_id WHERE ` + joinE(b.Onde) + `) `
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int FROM r`, b.Args...).Scan(&out.Total); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	t, err := satisfacao.Resumo(ctx, tx, f)
	if err != nil {
		return out, err
	}
	det := fmt.Sprintf("%d promotores · %d neutros · %d detratores", t.Promotores, t.Neutros, t.Detratores)
	if t.Respostas > 0 && t.Respostas < satisfacao.AmostraMinima {
		det += " · poucas respostas: interprete com cautela"
	}
	taxa := "sem pesquisas enviadas no período"
	if t.TaxaResposta != "" {
		taxa = fmt.Sprintf("%d enviadas · %s%% responderam", t.Enviadas, t.TaxaResposta)
	}
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Respostas", Valor: fmt.Sprint(t.Respostas), Tipo: "numero", Detalhe: taxa},
		{Rotulo: "Nota média", Valor: t.Media, Detalhe: "de 0 a 10"},
		{Rotulo: "NPS", Valor: t.NPS, Detalhe: det},
	}
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	if out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(r) FROM r ORDER BY %s %s,id%s", c.OrdemSQL, c.Direcao(), c.SQLJanela()), b.Args); err != nil {
		return out, err
	}
	out.TituloLinhas = "Respostas"
	for _, q := range []struct{ por, titulo string }{{"mes", "Por mês"}, {"loja", "Por loja"}, {"vendedor", "Por vendedor"}} {
		gs, err := satisfacao.Agrupar(ctx, tx, f, q.por)
		if err != nil {
			return out, err
		}
		out.Extras = append(out.Extras, BlocoSaida{Titulo: q.titulo, Colunas: colunasQuebra(map[string]string{"mes": "Mês", "loja": "Loja", "vendedor": "Vendedor"}[q.por]), Linhas: linhasQuebra(gs)})
	}
	return out, nil
}
