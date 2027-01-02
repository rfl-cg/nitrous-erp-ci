package relatorios

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

// EST-05: posição do estoque numa data passada («Posição em»), no MESMO relatório «Estoque».
//
// Método: soma do razão (estoque_movimentos) até o fim do dia em Brasília, por produto e loja, sem usar o saldo gravado. Foi preferida à
// volta «saldo de hoje menos o que veio depois» porque o razão é a fonte da verdade (o saldo gravado pode divergir; o diagnóstico de
// integridade aponta isso) e porque a mesma passada que soma até a data soma tudo, o que dá de graça o aviso de divergência. A volta
// lê só os movimentos recentes e ganha em datas próximas, mas herdaria o erro do saldo gravado; a medição está no teste de volume.
// O sinal do movimento é o de movimento.Aplicar (entrada soma, saída subtrai); a expressão está aqui para o relatório ficar
// autossuficiente e pode virar movimento.DeltaSQL quando o EST-03 entrar.
//
// Custo da data: o custo médio da loja é gravado em custo_historico a cada mudança (compra, transferência, devolução, reavaliação);
// vale a última linha até o fim do dia. Sem histórico antes da data, vale o custo de antes da primeira mudança posterior; sem histórico
// nenhum, o custo vigente da loja (o do cadastro não é histórico: edição manual do cadastro sem movimento não aparece no passado).
// Preço de venda por tabela não tem histórico: nessa visão as colunas de preço e os totais de venda ficam de fora. Produto criado depois da data não entra.
//
// Desempenho: o razão é lido UMA vez por pedido (CTE `p` materializada); totais, divergências e página saem do mesmo comando (funções de
// janela). Os custos do histórico só são buscados para as linhas da página (e uma passada barata nos pares com saldo para o cartão); só
// ordenar por custo obriga a buscá-los para todos. O custo é O(razão) por pedido: cada consulta soma os movimentos dos produtos filtrados.

// fimDoDiaPassado devolve o início do dia seguinte à data (fim do dia em Brasília) e se a data é anterior a hoje.
// Data vazia, de hoje ou futura vale como saldo atual.
func fimDoDiaPassado(data string) (time.Time, bool, error) {
	if data == "" {
		return time.Time{}, false, nil
	}
	d, ok := br.DataISOEm(data, br.Fuso)
	if !ok {
		return time.Time{}, false, apperr.Invalid(map[string]string{"posicao_em": br.MsgDataFormato})
	}
	if data >= br.Hoje() {
		return time.Time{}, false, nil
	}
	return d.AddDate(0, 0, 1), true, nil
}

// semColunasPreco tira as colunas de preço de venda (sem histórico), mantendo as demais; se só sobrarem elas, não mexe.
func semColunasPreco(cols []RelatorioColuna) []RelatorioColuna {
	out := make([]RelatorioColuna, 0, len(cols))
	for _, c := range cols {
		if !strings.HasPrefix(c.ID, "preco_") {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return cols
	}
	return out
}

// custoDaData é o custo médio da loja no fim do dia para o par da linha `q` (colunas leaf, loja, saldo, cm, cad); pf é o parâmetro do fim do dia.
func custoDaData(q, pf string) string {
	return `CASE WHEN ` + q + `.saldo<>0 THEN coalesce(
 (SELECT h.custo_depois FROM custo_historico h WHERE h.item_id=` + q + `.leaf AND h.loja_id=` + q + `.loja AND h.created_at<` + pf + ` ORDER BY h.created_at DESC,h.id DESC LIMIT 1),
 (SELECT coalesce(h.custo_antes,h.custo_depois) FROM custo_historico h WHERE h.item_id=` + q + `.leaf AND h.loja_id=` + q + `.loja AND h.created_at>=` + pf + ` ORDER BY h.created_at,h.id LIMIT 1),
 ` + q + `.cm,` + q + `.cad) ELSE 0 END`
}

const custoPorItem = `sum(q.saldo*q.custo) ct, coalesce(sum(greatest(q.saldo,0)*q.custo)/nullif(sum(greatest(q.saldo,0)),0),avg(q.custo)) cu`

func rodarPosicaoEm(ctx context.Context, tx pgx.Tx, c Consulta, fim time.Time) (Saida, error) {
	var out Saida
	if c.F["situacao_estoque"] != "" {
		return out, apperr.Invalid(map[string]string{"situacao_estoque": "A situação em estoque aplica-se apenas à posição atual: remova o filtro ou a data."})
	}
	from, args, err := itensBase(ctx, tx, c)
	if err != nil {
		return out, err
	}
	ca := db.NovasCondicoes().ComArgs(args...)
	pf := ca.Param(fim) + "::timestamptz"
	args = ca.Args
	from += " AND i.created_at<" + pf // produto criado depois da data não existia nela
	custoTodos := c.VerCustos && (c.OrdemSQL == "custo_unit" || c.OrdemSQL == "custo_total")
	fonteA, colsA, colsV := "p", "", ""
	if custoTodos {
		fonteA = `(SELECT p.*, ` + custoDaData("p", pf) + ` custo FROM p)`
		colsA = `, sum(saldo*custo) custo_total, coalesce(sum(greatest(saldo,0)*custo)/nullif(sum(greatest(saldo,0)),0),avg(custo)) cu`
		colsV = `,round(coalesce(a.custo_total,0),2) custo_total,round(coalesce(a.cu,0),2) custo_unit`
	}
	janelaCusto := ""
	if custoTodos {
		janelaCusto = `, coalesce(sum(custo_total) OVER (),0) _ct`
	}
	base := ` WITH b AS (SELECT i.id, e.atual, e.minimo, e.maximo` + from + `),
 p AS MATERIALIZED (SELECT b.id pai, x.id leaf, il.loja_id loja, il.atual gravado, il.custo_medio cm, x.custo+x.despesas_acessorias+x.outras_despesas cad, m.sd saldo, m.tot razao, m.n nmov
 FROM b JOIN itens i ON i.id=b.id JOIN itens x ON ((x.id=i.id AND NOT i.possui_variacoes) OR x.pai_id=i.id) AND x.deleted_at IS NULL
 JOIN item_lojas il ON il.item_id=x.id AND ($2::uuid IS NULL OR il.loja_id=$2::uuid) AND ($3::uuid[] IS NULL OR il.loja_id=ANY($3))
 CROSS JOIN LATERAL (SELECT coalesce(sum(CASE WHEN mv.tipo='entrada' THEN mv.quantidade ELSE -mv.quantidade END) FILTER (WHERE mv.created_at<` + pf + `),0) sd,
 coalesce(sum(CASE WHEN mv.tipo='entrada' THEN mv.quantidade ELSE -mv.quantidade END),0) tot, count(*) n
 FROM estoque_movimentos mv WHERE mv.item_id=x.id AND mv.loja_id=il.loja_id) m),
 a AS (SELECT pai id, sum(saldo) estoque, bool_or(nmov=0 AND gravado<>0) legado, bool_or(nmov>0 AND gravado<>razao) difere` + colsA + ` FROM ` + fonteA + ` q GROUP BY pai) `
	ordem := fmt.Sprintf("%s %s NULLS LAST,codigo,id", c.OrdemSQL, c.Direcao())
	sql := base + `, v AS (SELECT i.id,i.codigo,i.nome,coalesce(i.codigo_barras,'') barras,coalesce(u.sigla,'') unidade,
 trim_scale(coalesce(a.estoque,0)) estoque,trim_scale(b.minimo) minimo,trim_scale(b.maximo) maximo,trim_scale(coalesce(a.estoque,0)-b.minimo) diferenca` + colsV + `, app_localizacao_estoque(i.id) localizacao,
 coalesce(a.legado,false) legado, coalesce(a.difere,false) difere
 FROM b JOIN itens i ON i.id=b.id LEFT JOIN unidades u ON u.id=i.unidade_id LEFT JOIN a ON a.id=b.id),
 pg AS (SELECT v.*, count(*) OVER () _n, coalesce(sum(estoque) OVER (),0) _qtd, count(*) FILTER (WHERE legado) OVER () _legado, count(*) FILTER (WHERE difere) OVER () _difere` + janelaCusto + `
 FROM v ORDER BY ` + ordem + c.SQLJanela() + `) `
	if c.VerCustos && !custoTodos {
		// custo só das linhas da página; o cartão soma os pares com saldo sem reler o razão
		sql += `SELECT row_to_json(r) FROM (SELECT pg.*, round(coalesce(k.ct,0),2) custo_total, round(coalesce(k.cu,0),2) custo_unit,
 (SELECT coalesce(sum(z.saldo*z.custo),0) FROM (SELECT p.saldo, ` + custoDaData("p", pf) + ` custo FROM p WHERE p.saldo<>0) z) _ct
 FROM pg LEFT JOIN LATERAL (SELECT ` + custoPorItem + ` FROM (SELECT p.saldo, ` + custoDaData("p", pf) + ` custo FROM p WHERE p.pai=pg.id) q) k ON true ORDER BY ` + ordem + `) r`
	} else {
		sql += `SELECT row_to_json(pg) FROM pg ORDER BY ` + ordem
	}
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	linhas, err := jsonLinhas(ctx, tx, sql, args)
	if err != nil {
		return out, err
	}
	var qtd, total decimal.Decimal
	var legado, difere int
	if len(linhas) > 0 {
		l := linhas[0]
		out.Total, _ = strconv.Atoi(l["_n"])
		legado, _ = strconv.Atoi(l["_legado"])
		difere, _ = strconv.Atoi(l["_difere"])
		qtd = num.DecOuZero(l["_qtd"])
		total = num.DecOuZero(l["_ct"])
	} else if err := tx.QueryRow(ctx, ` WITH b AS (SELECT i.id`+from+`) SELECT count(*)::int FROM b`, args...).Scan(&out.Total); err != nil { // x:ok sql: from é fragmento literal da posição em data com $n
		return out, err // página além do fim (ou nenhum produto)
	}
	var partes []string
	if legado > 0 {
		partes = append(partes, fmt.Sprintf("%s sem movimento no razão (saldo legado)", itensN(legado)))
	}
	if difere > 0 {
		partes = append(partes, fmt.Sprintf("%s com saldo diferente do razão", itensN(difere)))
	}
	if len(partes) > 0 {
		out.Aviso = strings.Join(partes, "; ") + ": veja o diagnóstico de integridade"
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	out.Linhas = linhas
	dia := br.DataBREm(fim.AddDate(0, 0, -1))
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Quantidade", Valor: qtd.String(), Tipo: "numero", Detalhe: "unidades em estoque em " + dia},
		{Rotulo: "Custo total", Valor: total.StringFixed(2), Tipo: "dinheiro", Detalhe: "investido em estoque em " + dia, Custo: true},
	}
	return out, nil
}

// itensN diz «1 item» ou «N itens».
func itensN(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d itens", n)
}
