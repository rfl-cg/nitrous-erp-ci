package relatorios

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/br"
)

// LX-02: a "sobra" de cada venda = receita - custo - impostos da loja - comissão - taxas das formas de pagamento.
// Uma só consulta (sqlSobra) alimenta o relatório "Sobra por pedido" e a "Conta da venda" do pedido, para os dois
// nunca discordarem. Regras (as do LUXUS, ajustadas ao Nitrous):
//   - receita = total da venda - frete, já com os descontos de item e de cabeçalho e menos o que foi devolvido
//     (o frete cobrado é repassado à transportadora: não é receita nem custo);
//   - custo = custo travado em cada linha (pedido_itens.custo_unit) x quantidade não devolvida. Se a linha ficou sem
//     custo, usa o custo atual do cadastro e marca "custo estimado"; sem nenhum dos dois, marca "sem custo";
//   - impostos = alíquotas da loja (loja_aliquotas): sobre o preço de venda ou, se a linha da alíquota for "agregado",
//     só sobre (receita - custo) de cada item;
//   - comissão = percentual do item (ou, sem ele, do vendedor) sobre a receita do item, pela regra "integral" (V-06);
//   - taxas = por parcela da venda: valor x taxa da operadora + taxa fixa do banco da forma de pagamento.
//
// Custo por loja (OE-21): o custo de cada linha sai só da expressão custoLinhaSQL: o gravado na linha (já é o da loja que vendeu);
// na linha antiga sem custo gravado, o custo atual da loja da venda (ou, sem ele, o do cadastro).
const custoLinhaSQL = `CASE WHEN x.custo_unit > 0 THEN x.custo_unit WHEN x.tipo = 'produto' THEN coalesce((SELECT cl.custo_medio FROM item_lojas cl WHERE cl.item_id = x.item_id AND cl.loja_id = pe.loja_id), it.custo, 0) ELSE 0 END`

// sqlSobra devolve o trecho "WITH ped AS (...), ..., v AS (...) " para as consultas dos dois lados.
// where filtra a venda (alias p; s = situação da venda; l = loja) e só recebe condições montadas pelo servidor.
func sqlSobra(where string) string {
	return ` WITH ped AS (SELECT p.id,p.loja_id,l.nome loja,p.numero_venda numero,coalesce(p.data_venda::text,'') data,p.cliente_id,
 coalesce(nullif(cl.razao_social,''),cl.nome,'Consumidor') cliente,p.vendedor_id,coalesce(f.nome,'') vendedor,coalesce(f.comissao_pct,0) vend_pct,
 s.nome situacao,p.total,p.frete
 FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id JOIN lojas l ON l.id=p.loja_id
 LEFT JOIN pessoas cl ON cl.id=p.cliente_id LEFT JOIN funcionarios f ON f.id=p.vendedor_id
 WHERE ` + where + `),
 lin AS (SELECT pe.id pedido_id,x.ordem,x.item_id,it.nome,x.tipo,x.quantidade,x.quantidade-coalesce(dv.q,0) qtd_liq,
 x.quantidade*x.valor_unit bruto,
 greatest(CASE WHEN bt.bruto>0 THEN x.subtotal*(pe.total-pe.frete)/bt.bruto ELSE 0 END-coalesce(dv.v,0),0) rec,
 (` + custoLinhaSQL + `) cu,(x.custo_unit=0 AND x.tipo='produto' AND (` + custoLinhaSQL + `)>0) estimado,
 (x.tipo='produto' AND (` + custoLinhaSQL + `)=0) sem_custo,
 coalesce(it.comissao_pct,pe.vend_pct) com_pct
 FROM ped pe JOIN pedido_itens x ON x.pedido_id=pe.id JOIN itens it ON it.id=x.item_id
 JOIN LATERAL(SELECT sum(y.subtotal) bruto FROM pedido_itens y WHERE y.pedido_id=pe.id)bt ON true
 LEFT JOIN LATERAL(SELECT sum(di.quantidade) q,sum(di.valor) v FROM devolucao_itens di JOIN devolucoes d ON d.id=di.devolucao_id WHERE d.pedido_id=pe.id AND di.pedido_ordem=x.ordem)dv ON true),
 lc AS (SELECT *,qtd_liq*cu cmv,rec*com_pct/100 com FROM lin),
 agg AS (SELECT pedido_id,sum(bruto) bruto,sum(rec) receita,sum(cmv) cmv,sum(com) comissao,sum(greatest(rec-cmv,0)) agregado,
 bool_or(sem_custo) sem_custo,bool_or(estimado) estimado FROM lc GROUP BY pedido_id),
 imp AS (SELECT a.pedido_id,sum(round(CASE al.base WHEN 'preco' THEN a.receita ELSE a.agregado END*al.percentual/100,2)) impostos
 FROM agg a JOIN ped pe ON pe.id=a.pedido_id JOIN loja_aliquotas al ON al.loja_id=pe.loja_id GROUP BY a.pedido_id),
 tax AS (SELECT pp.pedido_id,sum(round(pp.valor*coalesce(fp.taxa_operadora,0)/100,2)+coalesce(fp.taxa_banco,0)) taxas
 FROM pedido_parcelas pp JOIN ped pe ON pe.id=pp.pedido_id LEFT JOIN formas_pagamento fp ON fp.id=pp.forma_id GROUP BY pp.pedido_id),
 res AS (SELECT pe.id,pe.loja_id,pe.loja,pe.numero,pe.data,pe.cliente_id,pe.cliente,pe.vendedor_id,pe.vendedor,pe.situacao,pe.frete,
 greatest(coalesce(a.bruto,0)-(pe.total-pe.frete),0) descontos,
 round(coalesce(a.receita,0),2) receita,round(coalesce(a.cmv,0),2) custo,coalesce(i.impostos,0)::numeric(14,2) impostos,
 round(coalesce(a.comissao,0),2) comissao,coalesce(t.taxas,0)::numeric(14,2) taxas,
 round(coalesce(a.receita,0),2)-round(coalesce(a.cmv,0),2)-coalesce(i.impostos,0)-round(coalesce(a.comissao,0),2)-coalesce(t.taxas,0) sobra,
 coalesce(a.sem_custo,false) sem_custo,coalesce(a.estimado,false) estimado,coalesce(a.receita,0) receita_bruta_calc,coalesce(a.agregado,0) agregado
 FROM ped pe LEFT JOIN agg a ON a.pedido_id=pe.id LEFT JOIN imp i ON i.pedido_id=pe.id LEFT JOIN tax t ON t.pedido_id=pe.id),
 v AS (SELECT res.*,CASE WHEN receita>0 THEN round(sobra*100/receita,2) ELSE 0 END margem,(sobra<0) prejuizo,
 concat_ws(' · ',CASE WHEN sobra<0 THEN 'Prejuízo' END,CASE WHEN sem_custo THEN 'Sem custo' END,CASE WHEN estimado THEN 'Custo estimado' END) alerta FROM res) `
}

func sobraPorPedido() *Def {
	d := &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver", PermCustos}, AceitaLoja: true, Run: rodarSobra, PeriodoMes: true,
		Info: RelatorioInfo{ID: "sobra", Grupo: GrupoVendas, Titulo: "Margem por pedido", Descricao: "Receita menos custo, impostos da loja, comissão e taxas de cada venda.", OrdemPadrao: "data", OrdemDesc: true, AbreGerado: true}}
	for _, f := range []struct{ id, nome, tipo string }{
		{"de", "Data da venda de", TipoData}, {"ate", "Data da venda até", TipoData}, {"cliente_id", "Cliente", TipoTexto}, {"vendedor_id", "Vendedor", TipoPessoa},
		{"situacao_id", "Situação", TipoTexto}, {"canal_id", "Canal", TipoTexto}, {"centro_custo_id", "Centro de custo", TipoTexto}} {
		d.Info.Filtros = append(d.Info.Filtros, RelatorioFiltro{ID: f.id, Rotulo: f.nome, Tipo: f.tipo})
	}
	d.Info.Filtros = append(d.Info.Filtros,
		RelatorioFiltro{ID: "tipo", Rotulo: "Tipo", Tipo: TipoEscolha, Opcoes: []RelatorioOpcao{{"produto", "Produtos"}, {"servico", "Serviços"}}},
		RelatorioFiltro{ID: "resultado", Rotulo: "Resultado", Tipo: TipoEscolha, Opcoes: []RelatorioOpcao{{"prejuizo", "Somente com prejuízo"}, {"sem_custo", "Somente com item sem custo"}, {"estimado", "Somente com custo estimado"}}})
	for _, c := range []struct {
		id, nome, tipo, ordem string
		padrao                bool
	}{
		{"numero", "Nº", TipoNumero, "numero", true}, {"data", "Data", TipoData, "data", true}, {"cliente", "Cliente", TipoTexto, "cliente", true}, {"receita", "Receita", TipoDinheiro, "receita", true},
		{"custo", "Custo", TipoDinheiro, "custo", true}, {"impostos", "Impostos", TipoDinheiro, "impostos", true}, {"comissao", "Comissão", TipoDinheiro, "comissao", true}, {"taxas", "Taxas", TipoDinheiro, "taxas", true},
		{"sobra", "Margem (R$)", TipoDinheiro, "sobra", true}, {"margem", "Margem (%)", TipoNumero, "margem", true}, {"alerta", "Alertas", TipoSelo, "alerta", true},
		{"loja", "Loja", TipoTexto, "loja", false}, {"vendedor", "Vendedor", TipoTexto, "vendedor", false}, {"situacao", "Situação", TipoSelo, "situacao", false},
		{"frete", "Frete (repassado)", TipoDinheiro, "frete", false}, {"descontos", "Descontos", TipoDinheiro, "descontos", false}} {
		d.Info.Colunas = append(d.Info.Colunas, RelatorioColuna{ID: c.id, Titulo: c.nome, Tipo: c.tipo, Ordem: c.ordem, Padrao: c.padrao, Custo: true})
	}
	return d
}

func rodarSobra(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b := &db.Condicoes{}
	if err := filtrosVenda(ctx, tx, c, b); err != nil {
		return out, err
	}
	base := sqlSobra(strings.Join(b.Onde, " AND "))
	filtro := ""
	switch c.F["resultado"] {
	case "prejuizo":
		filtro = " WHERE prejuizo"
	case "sem_custo":
		filtro = " WHERE sem_custo"
	case "estimado":
		filtro = " WHERE estimado"
	}
	var rec, cus, imp, com, tax, sob decimal.Decimal
	var neg int
	err := tx.QueryRow(ctx, base+`SELECT count(*)::int,coalesce(sum(receita),0),coalesce(sum(custo),0),coalesce(sum(impostos),0),coalesce(sum(comissao),0),coalesce(sum(taxas),0),coalesce(sum(sobra),0),count(*) FILTER (WHERE prejuizo)::int FROM v`+filtro, b.Args...).
		Scan(&out.Total, &rec, &cus, &imp, &com, &tax, &sob, &neg)
	if err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	margem := decimal.Zero
	if rec.IsPositive() {
		margem = sob.Mul(decimal.NewFromInt(100)).Div(rec)
	}
	m := func(d decimal.Decimal) string { return br.Moeda(d.StringFixed(2)) }
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Receita", Valor: rec.StringFixed(2), Tipo: "dinheiro", Detalhe: detalheVendasSemFrete(out.Total), Custo: true},
		{Rotulo: "Custo", Valor: cus.StringFixed(2), Tipo: "dinheiro", Custo: true},
		{Rotulo: "Impostos da loja", Valor: imp.StringFixed(2), Tipo: "dinheiro", Detalhe: "estimativa pelas alíquotas da loja", Custo: true},
		{Rotulo: "Comissão e taxas", Valor: com.Add(tax).StringFixed(2), Tipo: "dinheiro", Detalhe: fmt.Sprintf("R$ %s de comissão · R$ %s de taxas", m(com), m(tax)), Custo: true},
		{Rotulo: "Margem", Valor: sob.StringFixed(2), Tipo: "dinheiro", Detalhe: fmt.Sprintf("%s%% da receita · %d com prejuízo", br.Moeda(margem.StringFixed(2)), neg), Custo: true},
	}
	dir := c.Direcao()
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros; filtro é um de quatro literais
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(v) FROM v%s ORDER BY %s %s,numero %s,id%s", filtro, c.OrdemSQL, dir, dir, c.SQLJanela()), b.Args)
	return out, err
}

// sobraPorChave devolve a sobra (LX-03) de cada produto (produtos=true, pelo item_id) ou de cada cliente, com a mesma conta
// do «Sobra por pedido» (sqlSobra) e os filtros da curva ABC. No produto, os impostos e as taxas da venda são rateados pela
// receita da linha; a venda sem cliente fica de fora da curva de clientes. As duas listas têm o mesmo tamanho.
func sobraPorChave(ctx context.Context, tx pgx.Tx, c Consulta, produtos bool) (chaves, valores []string, err error) {
	b := &db.Condicoes{}
	if err = filtrosVenda(ctx, tx, semFiltros(c, "tipo", "classe"), b); err != nil {
		return nil, nil, err
	}
	q := sqlSobra(strings.Join(b.Onde, " AND "))
	if produtos {
		cond := "true"
		switch c.F["tipo"] {
		case "produto":
			cond = "lc.tipo='produto'"
		case "servico":
			cond = "lc.tipo='servico'"
		}
		q += `SELECT lc.item_id::text,round(sum(lc.rec-lc.cmv-lc.com-coalesce((v.impostos+v.taxas)*lc.rec/nullif(v.receita,0),0)),2)::text
 FROM lc JOIN v ON v.id=lc.pedido_id WHERE ` + cond + ` GROUP BY 1`
	} else {
		q += `SELECT cliente_id::text,round(sum(sobra),2)::text FROM v WHERE cliente_id IS NOT NULL GROUP BY 1`
	}
	rows, err := tx.Query(ctx, q, b.Args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	chaves, valores = []string{}, []string{}
	for rows.Next() {
		var k, v string
		if err = rows.Scan(&k, &v); err != nil {
			return nil, nil, err
		}
		chaves, valores = append(chaves, k), append(valores, v)
	}
	return chaves, valores, rows.Err()
}

// pedeSobra diz se a consulta usa a sobra (coluna escolhida ou ordenação por ela): sem isso a conta, que é pesada, nem roda.
func pedeSobra(c Consulta) bool {
	if c.OrdemSQL == "sobra" {
		return true
	}
	for _, col := range c.Colunas {
		if col.ID == "sobra" {
			return true
		}
	}
	return false
}
