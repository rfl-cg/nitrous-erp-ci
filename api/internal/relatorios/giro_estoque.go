package relatorios

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

// LX-14c: Giro do estoque (parado, giro, cobertura e ruptura). Uma linha por item vendável (a variação, quando há) e por loja, com
// o saldo, o custo médio da loja (OE-21), o capital parado (saldo × custo médio), a última venda, os dias sem venda, o giro, a
// cobertura e a ruptura. Vendas = pedido_itens de produto das vendas concretizadas (condVendaEfetivadaSQL, a regra da Sobra por
// pedido), até hoje.
//
// Parte do «Estoque parado» (EST-07) e não repete o que ele já resolve: os mesmos filtros de loja, grupo, fornecedor e marca
// (filtrosSaldoItens), o mesmo critério de «parado» (dias_parado, padrão ParadoDiasPadrao; sem venda vale a última entrada), o mesmo
// custo da loja (custoLoja), a mesma venda efetivada e a mesma curva A/B/C (sqlClasseCurva). O que ele acrescenta é o giro, a
// cobertura, a ruptura e a curva do capital parado.
//
// Regras:
//   - parado: saldo > 0 e sem venda há pelo menos `dias_parado` dias (padrão 90). Item que nunca vendeu conta desde a última entrada,
//     para um produto recém-chegado não nascer «parado»; sem venda e sem entrada, é parado;
//   - ruptura: saldo <= 0 e com venda nos últimos `dias_ruptura` dias (padrão 30);
//   - giro = quantidade vendida no período ÷ estoque médio (média do saldo no começo e no fim do período, reconstruídos
//     do saldo atual menos as movimentações); período padrão: últimos 90 dias;
//   - cobertura (dias) = saldo ÷ venda média diária do período;
//   - capital = saldo positivo × custo médio da loja (sem ele, o custo do cadastro). Custo, capital e a classe da
//     curva só existem para quem tem relatorios.custos.ver; o servidor omite as colunas, os cartões e o gráfico.
//   - curva de capital parado: ranking dos itens parados pelo capital, classes A (até 80%), B (até 95%) e C.
// As quantidades são das vendas, brutas, sem abater devoluções (o capital parado não depende delas). O saldo de abertura e de
// fechamento do período saem do saldo atual menos as movimentações (estoque_movimentos).

const (
	RelatorioGiroEstoqueID = "giro-estoque"
	RupturaDiasPadrao      = 30
	paradoPeriodoDias      = 90
)

// RelatorioParams.DiasRuptura é o único filtro novo do relatório (dias_ruptura); o limite de «parado» é o dias_parado do EST-07.

var opcoesSituacaoParado = []RelatorioOpcao{{"parado", "Parado"}, {"ruptura", "Ruptura"}, {"em_giro", "Em giro"}}

func giroEstoque() *Def {
	return &Def{Perms: PermsSaldoVenda, AceitaLoja: true, LojaPadrao: "todas", Run: rodarGiroEstoque,
		Info: RelatorioInfo{ID: RelatorioGiroEstoqueID, Grupo: GrupoEstoque, Titulo: "Giro do estoque",
			Descricao:   "Capital parado, última venda, giro, cobertura e ruptura de cada item por loja, com a curva A/B/C do capital parado. Quantidades brutas, sem devoluções. A lista simples de itens sem venda é o relatório «Estoque parado».",
			OrdemPadrao: "dias_sem_venda", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"de", "Período de (giro e cobertura)", TipoData, nil}, {"ate", "Período até", TipoData, nil},
				{"dias_parado", "Parado há (dias sem venda)", TipoTexto, nil}, {"dias_ruptura", "Ruptura: vendeu nos últimos (dias)", TipoTexto, nil},
				{"situacao", "Situação", TipoEscolha, opcoesSituacaoParado},
				{"grupo_id", "Categoria", TipoTexto, nil}, {"marca", "Marca", TipoTexto, nil}, {"fornecedor_id", "Fornecedor", TipoTexto, nil},
			}),
			Colunas: colunasDe([]colunaDef{
				{"nome", "Item", TipoTexto, "lower(nome)", true, false}, {"loja", "Loja", TipoTexto, "lower(loja)", true, false},
				{"saldo", "Saldo", TipoNumero, "saldo", true, false}, {"custo_medio", "Custo médio", TipoDinheiro, "custo_medio", true, true},
				{"capital", "Capital em estoque", TipoDinheiro, "capital", true, true},
				{"ultima_venda", "Última venda", TipoData, "ultima_venda", true, false}, {"dias_sem_venda", "Dias sem venda", TipoNumero, "dias_sem_venda", true, false},
				{"vendido", "Vendido no período", TipoNumero, "vendido", true, false}, {"giro", "Giro", TipoNumero, "giro", true, false},
				{"cobertura", "Cobertura (dias)", TipoNumero, "cobertura", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false},
				{"classe", "Classe do capital", TipoSelo, "classe", false, true},
				{"codigo", "Cód. interno", TipoTexto, "codigo", false, false}, {"grupo", "Categoria", TipoTexto, "lower(grupo)", false, false}, {"marca", "Marca", TipoTexto, "lower(marca)", false, false},
			})}}
}

// paradoPeriodo resolve o período do giro: padrão, os últimos 90 dias; nunca depois de hoje.
func paradoPeriodo(f map[string]string) (de, ate string, dias int, err error) {
	hoje, _ := time.Parse("2006-01-02", br.Hoje())
	fim, ini := hoje, hoje.AddDate(0, 0, -(paradoPeriodoDias-1))
	if v := f["ate"]; v != "" {
		if fim, err = time.Parse("2006-01-02", v); err != nil {
			return
		}
		if f["de"] == "" {
			ini = fim.AddDate(0, 0, -(paradoPeriodoDias - 1))
		}
	}
	if v := f["de"]; v != "" {
		if ini, err = time.Parse("2006-01-02", v); err != nil {
			return
		}
	}
	if fim.After(hoje) {
		fim = hoje
	}
	if ini.After(fim) {
		ini = fim
	}
	return ini.Format("2006-01-02"), fim.Format("2006-01-02"), int(fim.Sub(ini).Hours()/24) + 1, nil
}

func rodarGiroEstoque(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	diasParado, err := inteiroInativos(c.F, "dias_parado", ParadoDiasPadrao, 1, 3650)
	if err != nil {
		return out, err
	}
	diasRuptura, err := inteiroInativos(c.F, "dias_ruptura", RupturaDiasPadrao, 1, 3650)
	if err != nil {
		return out, err
	}
	de, ate, diasPeriodo, err := paradoPeriodo(c.F)
	if err != nil {
		return out, err
	}
	b := db.NovasCondicoes().ComArgs(br.Hoje()) // $1: hoje
	b.Raw(condItemSaldoSQL)
	if err := filtrosSaldoItens(ctx, tx, c, b); err != nil {
		return out, err
	}
	pDe, pAte, pRuptura, pParado, pPeriodo, pJanela := b.Param(de), b.Param(ate), b.Param(diasRuptura), b.Param(diasParado), b.Param(diasPeriodo), b.Param(paradoJanela(de, diasParado))
	vLoja := ""
	if c.LojasFiltrar {
		vLoja = " AND p.loja_id=ANY(" + b.Param(c.Lojas) + "::uuid[])"
	}
	situacao := "true"
	switch c.F["situacao"] {
	case "parado":
		situacao = "parado"
	case "ruptura":
		situacao = "ruptura"
	case "em_giro":
		situacao = "NOT parado AND NOT ruptura"
	}

	// it: o saldo de cada item vendável por loja; v: as vendas dele; b: os indicadores; p: a curva do capital parado
	base := ` WITH it AS (
 SELECT x.id item_id,il.loja_id,l.nome loja,x.codigo,
  CASE WHEN pa.id IS NOT NULL THEN pa.nome||' · '||coalesce(nullif(x.variacao,''),x.nome) ELSE x.nome END nome,
  coalesce(g.nome,'') grupo,coalesce(coalesce(pa.campos_extras,x.campos_extras)->>'marca','') marca,
  il.atual saldo,coalesce(` + custoLoja + `,0) custo,en.ultima_entrada
 FROM item_lojas il JOIN itens x ON x.id=il.item_id JOIN lojas l ON l.id=il.loja_id
 LEFT JOIN itens pa ON pa.id=x.pai_id LEFT JOIN grupos_produtos g ON g.id=coalesce(pa.grupo_id,x.grupo_id)` + lateralUltimaEntradaSQL + `
 WHERE ` + strings.Join(b.Onde, " AND ") + `),
 v AS (
 SELECT pi.item_id,p.loja_id,max(p.data_venda) ultima,
  coalesce(sum(pi.quantidade) FILTER (WHERE p.data_venda BETWEEN ` + pDe + `::date AND ` + pAte + `::date),0) qtd_periodo,
  coalesce(sum(pi.quantidade) FILTER (WHERE p.data_venda > $1::date-` + pRuptura + `::int),0) qtd_recente
 FROM pedido_itens pi JOIN pedidos p ON p.id=pi.pedido_id JOIN situacoes_pedido sp ON sp.id=p.situacao_venda_id
 WHERE pi.tipo='produto' AND pi.item_id IN (SELECT item_id FROM it) AND ` + condVendaEfetivadaSQL + `
  AND p.data_venda<=$1::date AND p.data_venda>=` + pJanela + `::date` + vLoja + `
 GROUP BY pi.item_id,p.loja_id),
 b AS (
 SELECT it.*,v.ultima,coalesce(v.qtd_periodo,0) qtd_periodo,
  $1::date-coalesce(v.ultima,it.ultima_entrada) dias,
  greatest(it.saldo,0)*it.custo capital,` + pPeriodo + `::int dper,
  (it.saldo>0 AND coalesce($1::date-coalesce(v.ultima,it.ultima_entrada)>=` + pParado + `::int,true)) parado,
  (it.saldo<=0 AND coalesce(v.qtd_recente,0)>0) ruptura
 FROM it LEFT JOIN v ON v.item_id=it.item_id AND v.loja_id=it.loja_id),
 e AS (SELECT * FROM b WHERE saldo>0 OR ruptura),
 p AS (
 SELECT item_id,loja_id,row_number() OVER w pos,sum(capital) OVER w acum,sum(capital) OVER () total
 FROM e WHERE parado AND capital>0 WINDOW w AS (ORDER BY capital DESC,item_id,loja_id)),
 k AS (
 SELECT e.*,CASE WHEN p.pos IS NULL THEN '' ELSE ` + sqlClasseCurva + ` END classe,p.pos
 FROM e LEFT JOIN p ON p.item_id=e.item_id AND p.loja_id=e.loja_id) `

	suf := ""
	if !c.LojasFiltrar || len(c.Lojas) > 1 {
		suf = "||' · '||loja"
	}
	graf := `'[]'::jsonb`
	if c.VerCustos && c.Limite > 0 {
		graf = `coalesce((SELECT jsonb_agg(jsonb_build_array(rot,capital::text,round(acum*100/total,2)::text,classe) ORDER BY pos)
 FROM (SELECT z.nome` + suf + ` rot,z.capital,z.acum,z.total,z.classe,z.pos FROM (SELECT k.*,p.acum,p.total FROM k JOIN p ON p.item_id=k.item_id AND p.loja_id=k.loja_id) z
 ORDER BY z.pos LIMIT ` + fmt.Sprint(maxPontosGrafico) + `) y),'[]'::jsonb)`
	}
	ordem := fmt.Sprintf("%s %s NULLS LAST,codigo,item_id,loja_id", c.OrdemSQL, c.Direcao())
	pagina := fmt.Sprintf(" ORDER BY %s LIMIT %d OFFSET %d", ordem, c.Limite, c.Offset) //janela:ok motor de relatórios: Limite e Offset já vêm conferidos do service
	// Uma só consulta: os cartões, a curva e a página saem do mesmo `k` (materializado uma vez). O saldo de abertura e de
	// fechamento do período são reconstruídos do saldo atual menos as movimentações depois de cada data, só para as linhas
	// da página (ou para todas, quando a ordenação é por giro ou cobertura).
	porGiro := c.OrdemSQL == "giro" || c.OrdemSQL == "cobertura"
	pg0, final := " SELECT * FROM r0"+pagina, ""
	if porGiro {
		pg0, final = " SELECT * FROM r0", pagina
	}
	sql := base + `, s AS (SELECT count(*) FILTER (WHERE ` + situacao + `)::int n,count(*) FILTER (WHERE parado)::int np,count(*) FILTER (WHERE ruptura)::int nr,count(*)::int nl,
 coalesce(sum(capital) FILTER (WHERE parado),0) cp,coalesce(sum(capital),0) ct FROM k),
 g AS (SELECT ` + graf + ` pts),
 r0 AS (SELECT item_id,loja_id,codigo,nome,loja,grupo,marca,saldo,round(custo,2) custo_medio,round(capital,2) capital,ultima ultima_venda,dias dias_sem_venda,
  qtd_periodo vendido,dper,CASE WHEN ruptura THEN 'Ruptura' WHEN parado THEN 'Parado' ELSE 'Em giro' END situacao,classe
  FROM k WHERE ` + situacao + `),
 pg0 AS (` + pg0 + `),
 pg AS (SELECT q.*,CASE WHEN q.em>0 THEN round(q.vendido/q.em,2) END giro,CASE WHEN q.saldo>0 AND q.vendido>0 THEN round(q.saldo*q.dper/q.vendido,0) END cobertura
  FROM (SELECT pg0.*,((pg0.saldo-mv.desde)+(pg0.saldo-mv.depois))/2 em FROM pg0
   CROSS JOIN LATERAL (SELECT coalesce(sum(CASE WHEN m.tipo='entrada' THEN m.quantidade ELSE -m.quantidade END),0) desde,
     coalesce(sum(CASE WHEN m.tipo='entrada' THEN m.quantidade ELSE -m.quantidade END) FILTER (WHERE m.created_at >= (` + pAte + `::date+1)::timestamp AT TIME ZONE 'America/Sao_Paulo'),0) depois
    FROM estoque_movimentos m WHERE m.item_id=pg0.item_id AND m.loja_id=pg0.loja_id AND m.created_at >= (` + pDe + `::date)::timestamp AT TIME ZONE 'America/Sao_Paulo') mv) q)
 SELECT s.n,s.np,s.nr,s.nl,s.cp,s.ct,g.pts::text,(SELECT coalesce(jsonb_agg(to_jsonb(f) ORDER BY ` + ordem + `),'[]'::jsonb) FROM (
  SELECT item_id,loja_id,codigo,nome,loja,grupo,marca,trim_scale(saldo) saldo,custo_medio,capital,ultima_venda,dias_sem_venda,trim_scale(vendido) vendido,giro,cobertura,situacao,classe
  FROM pg` + final + `) f)::text FROM s,g`

	var n, nParado, nRuptura, nLinhas int
	var capParado, capTotal decimal.Decimal
	var pts, linhas string
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC, janela por inteiros; situacao é um de quatro literais e os filtros vão em $n
	if err := tx.QueryRow(ctx, sql, b.Args...).Scan(&n, &nParado, &nRuptura, &nLinhas, &capParado, &capTotal, &pts, &linhas); err != nil {
		return out, err
	}
	out.Total = n
	if c.Exportar && n > c.Limite {
		return out, nil
	}
	pct := decimal.Zero
	if capTotal.IsPositive() {
		pct = capParado.Mul(decimal.NewFromInt(100)).Div(capTotal)
	}
	const nota = " · os cartões ignoram o filtro Situação"
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Capital parado", Valor: capParado.StringFixed(2), Tipo: "dinheiro", Custo: true,
			Detalhe: fmt.Sprintf("%s%% do capital em estoque · %s", br.Moeda(pct.StringFixed(2)), detalheEstoqueParado(diasParado)) + nota},
		{Rotulo: "Capital em estoque", Valor: capTotal.StringFixed(2), Tipo: "dinheiro", Custo: true, Detalhe: "saldo × custo médio da loja" + nota},
		{Rotulo: "Itens parados", Valor: fmt.Sprint(nParado), Tipo: "numero", Detalhe: fmt.Sprintf("de %d itens com saldo ou ruptura", nLinhas) + nota},
		{Rotulo: "Em ruptura", Valor: fmt.Sprint(nRuptura), Tipo: "numero", Detalhe: fmt.Sprintf("sem saldo e com venda nos últimos %d dias", diasRuptura) + nota},
	}
	if out.Grafico, err = graficoParado(pts); err != nil {
		return out, err
	}
	var brutas []map[string]any
	dec := json.NewDecoder(strings.NewReader(linhas))
	dec.UseNumber()
	if err := dec.Decode(&brutas); err != nil {
		return out, err
	}
	for _, l := range brutas {
		out.Linhas = append(out.Linhas, linhaJSON(l))
	}
	return out, nil
}

// paradoJanela é a data mais antiga em que as vendas são lidas: 2 anos (ou o limite de «parado», se maior) e nunca depois do
// início do período do giro. Venda mais antiga que isso não aparece em «Última venda»; os dias contam desde o cadastro.
func paradoJanela(de string, diasParado int) string {
	hoje, _ := time.Parse("2006-01-02", br.Hoje())
	janela := hoje.AddDate(0, 0, -max(730, diasParado))
	if ini, err := time.Parse("2006-01-02", de); err == nil && ini.Before(janela) {
		janela = ini
	}
	return janela.Format("2006-01-02")
}

// graficoParado lê as barras da curva do capital parado ([nome, capital, % acumulada, classe] por ponto).
func graficoParado(pts string) (*RelatorioGrafico, error) {
	var l [][]string
	if err := json.Unmarshal([]byte(pts), &l); err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, nil
	}
	g := &RelatorioGrafico{Pontos: []RelatorioPonto{}}
	for _, p := range l {
		vd := num.DecOuZero(p[1])
		g.Pontos = append(g.Pontos, RelatorioPonto{Rotulo: p[0], Valor: vd.StringFixed(2), Acumulado: p[2], Classe: p[3]})
	}
	g.Titulo = fmt.Sprintf("Os %d itens com mais capital parado", len(g.Pontos))
	if len(g.Pontos) == 1 {
		g.Titulo = "O item com mais capital parado"
	}
	g.Subtitulo = "Barras com o capital parado de cada item; a linha mostra o percentual acumulado"
	return g, nil
}
