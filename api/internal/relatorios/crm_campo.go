package relatorios

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
)

// CRM-G09 (L7): os relatórios das visitas de campo (motivo de visita sem venda e produtividade por vendedor). Leem o que o check-in e o
// check-out já gravam (tabela visitas); o recorte de período, vendedor e loja é o dos outros relatórios do CRM, com a loja da própria visita.

// visitasDe é o WHERE das visitas do período, dentro do que o nível «Rotas e visitas» da pessoa alcança.
func (f FiltroCRM) visitasDe(alcance acesso.Predicado) (string, []any) {
	b := &db.Condicoes{}
	b.Add("v.dia >= ?::date", f.De)
	b.Add("v.dia <= ?::date", f.Ate)
	if f.Vendedor != nil {
		b.Add("v.vendedor_id = ?", *f.Vendedor)
	}
	if f.FiltrarLojas {
		b.Add("v.loja_id = ANY(?::uuid[])", f.Lojas)
	}
	cond, args := alcance.AnexarA(b.Args, "v")
	onde := joinE(b.Onde)
	if cond != "" {
		onde += " AND " + cond
	}
	return onde, args
}

// escopoVisitas é o recorte dos relatórios de visitas: o do CRM, com o período completo, e o alcance de «Rotas e visitas» (o mesmo
// da tela de rotas: fora do modo ativo, neutro).
func escopoVisitas(ctx context.Context, tx pgx.Tx, c Consulta) (FiltroCRM, acesso.Predicado, error) {
	f, err := escopoRelatorioCRM(ctx, tx, c)
	if err != nil {
		return f, acesso.Predicado{}, err
	}
	alcance, err := acesso.EscopoDaConfiguracao(ctx, tx, acesso.DomVisitas, acesso.OpVer)
	if err != nil {
		return f, alcance, err
	}
	f, err = f.periodo()
	return f, alcance, err
}

func crmVisitasSemVenda() *Def {
	return &Def{Perms: PermsCRMFunil, AceitaLoja: true, LojaPadrao: "todas", PeriodoMes: true, Run: rodarVisitasSemVenda,
		Info: RelatorioInfo{ID: "crm-visitas-sem-venda", Grupo: GrupoVendas, Titulo: "Visitas sem venda: motivos",
			Descricao:   "Por que as visitas do período terminaram sem pedido. A visita com mais de um motivo conta em cada um, então a soma dos percentuais pode exceder 100%.",
			OrdemPadrao: "visitas", OrdemDesc: true, AbreGerado: true, Filtros: crmFiltrosBase(),
			Colunas: colunasDe([]colunaDef{
				{"motivo", "Motivo", TipoTexto, "lower(motivo)", true, false}, {"visitas", "Visitas", TipoNumero, "visitas", true, false},
				{"pct", "% das visitas sem venda", TipoNumero, "pct", true, false}, {"clientes", "Clientes", TipoNumero, "clientes", true, false},
			})}}
}

func rodarVisitasSemVenda(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	f, alcance, err := escopoVisitas(ctx, tx, c)
	if err != nil {
		return out, err
	}
	onde, args := f.visitasDe(alcance)
	var concluidas, semVenda int
	// x:ok sql: onde vem de condições literais, valores em args
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE v.resultado IN ('pedido', 'sem_pedido'))::int, count(*) FILTER (WHERE v.resultado = 'sem_pedido')::int
		FROM visitas v WHERE `+onde, args...).Scan(&concluidas, &semVenda); err != nil {
		return out, err
	}
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Visitas concluídas", Valor: fmt.Sprint(concluidas), Tipo: "numero", Detalhe: "com check-out"},
		{Rotulo: "Sem venda", Valor: fmt.Sprint(semVenda), Tipo: "numero"},
	}
	if concluidas > 0 {
		p := fmt.Sprintf("%.1f", 100*float64(semVenda)/float64(concluidas))
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "% sem venda", Valor: p + "%", Detalhe: "das visitas concluídas", Percentual: p})
	}
	base := `WITH s AS (SELECT v.id, v.pessoa_id, coalesce(nullif(btrim(m), ''), 'Sem motivo informado') motivo
			FROM visitas v CROSS JOIN LATERAL unnest(string_to_array(CASE WHEN v.motivo_sem_pedido = '' THEN ' ' ELSE v.motivo_sem_pedido END, ',')) m
			WHERE v.resultado = 'sem_pedido' AND ` + onde +
		// x:ok confere: contagem do percentual do relatório, não confere ids recebidos
		`),
		r AS (SELECT motivo id, motivo, count(DISTINCT id)::int visitas, count(DISTINCT pessoa_id)::int clientes,
			round(100.0 * count(DISTINCT id) / nullif((SELECT count(DISTINCT id) FROM s), 0), 1) pct FROM s GROUP BY motivo) `
	// x:ok sql: base é literal e onde vem de condições literais, valores em args
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int FROM r`, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	return paginaCRM(ctx, tx, c, base, args, out)
}

func crmProdutividadeCampo() *Def {
	return &Def{Perms: PermsCRMFunil, AceitaLoja: true, LojaPadrao: "todas", PeriodoMes: true, Run: rodarProdutividadeCampo,
		Info: RelatorioInfo{ID: "crm-produtividade-campo", Grupo: GrupoVendas, Titulo: "Produtividade de campo",
			Descricao:   "Por vendedor, nas visitas do período: quantas foram feitas, em quantos dias, quantas resultaram em pedido,  o tempo médio no cliente e as que exigem atenção (curtas, sem check-out e fora do ponto).",
			OrdemPadrao: "visitas", OrdemDesc: true, AbreGerado: true, Filtros: crmFiltrosBase(),
			Colunas: colunasDe([]colunaDef{
				{"vendedor", "Vendedor", TipoTexto, "lower(vendedor)", true, false}, {"visitas", "Visitas", TipoNumero, "visitas", true, false},
				{"clientes", "Clientes visitados", TipoNumero, "clientes", true, false}, {"dias", "Dias em campo", TipoNumero, "dias", true, false},
				{"por_dia", "Visitas por dia", TipoNumero, "por_dia", true, false}, {"com_pedido", "Com pedido", TipoNumero, "com_pedido", true, false},
				{"pct_pedido", "% com pedido", TipoNumero, "pct_pedido", true, false}, {"minutos", "Minutos por visita", TipoNumero, "minutos", true, false},
				{"curtas", "Curtas", TipoNumero, "curtas", true, false}, {"sem_checkout", "Sem check-out", TipoNumero, "sem_checkout", true, false},
				{"contestadas", "Fora do ponto", TipoNumero, "contestadas", true, false},
			})}}
}

func rodarProdutividadeCampo(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	f, alcance, err := escopoVisitas(ctx, tx, c)
	if err != nil {
		return out, err
	}
	onde, args := f.visitasDe(alcance)
	var visitas, vendedores, comPedido, concluidas, diasVendedor int
	// x:ok sql: onde vem de condições literais, valores em args
	if err := tx.QueryRow(ctx, `SELECT count(*)::int, count(DISTINCT v.vendedor_id)::int, count(*) FILTER (WHERE v.resultado = 'pedido')::int,
		count(*) FILTER (WHERE v.resultado IN ('pedido', 'sem_pedido'))::int, count(DISTINCT (v.vendedor_id, v.dia))::int
		FROM visitas v WHERE `+onde, args...).Scan(&visitas, &vendedores, &comPedido, &concluidas, &diasVendedor); err != nil {
		return out, err
	}
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Visitas", Valor: fmt.Sprint(visitas), Tipo: "numero"},
		{Rotulo: "Vendedores em campo", Valor: fmt.Sprint(vendedores), Tipo: "numero"},
	}
	if diasVendedor > 0 {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Visitas por dia", Valor: fmt.Sprintf("%.1f", float64(visitas)/float64(diasVendedor)), Detalhe: "por vendedor, nos dias com visita"})
	}
	if concluidas > 0 {
		p := fmt.Sprintf("%.1f", 100*float64(comPedido)/float64(concluidas))
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "% com pedido", Valor: p + "%", Detalhe: fmt.Sprintf("%d de %d visitas concluídas", comPedido, concluidas), Percentual: p})
	}
	base := `WITH r AS (SELECT v.vendedor_id::text id, fu.nome vendedor, count(*)::int visitas, count(DISTINCT v.pessoa_id)::int clientes,
			count(DISTINCT v.dia)::int dias, round(count(*)::numeric / count(DISTINCT v.dia), 1) por_dia,
			count(*) FILTER (WHERE v.resultado = 'pedido')::int com_pedido,
			round(100.0 * count(*) FILTER (WHERE v.resultado = 'pedido') / nullif(count(*) FILTER (WHERE v.resultado IN ('pedido', 'sem_pedido')), 0), 1) pct_pedido,
			round((avg(v.duracao_s) / 60)::numeric, 1) minutos, count(*) FILTER (WHERE v.curta)::int curtas,
			count(*) FILTER (WHERE v.resultado = 'sem_checkout')::int sem_checkout,
			count(*) FILTER (WHERE v.status = 'contestada' AND v.revisao IS DISTINCT FROM 'aceita')::int contestadas
		FROM visitas v JOIN funcionarios fu ON fu.id = v.vendedor_id WHERE ` + onde + ` GROUP BY v.vendedor_id, fu.nome) `
	out.Total = vendedores
	return paginaCRM(ctx, tx, c, base, args, out)
}
