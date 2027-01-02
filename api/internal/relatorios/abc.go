package relatorios

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Clientes que mais compram e Curva ABC de produtos e de clientes (prints 537–540 e 561–591).
//
// Todos leem as mesmas vendas dos relatórios R-02 e R-03 (filtrosVenda: venda concretizada, não excluída, lojas do
// usuário). Nos produtos, a linha é a de sqlLinhas, com o mesmo rateio de desconto e frete do Produtos vendidos; nos
// clientes, o valor da venda é o p.total do Relatório de vendas. Venda sem cliente («Consumidor») fica de fora dos dois
// relatórios de clientes.
//
// Custo, lucro e margem (decisão do Rafael, 16/11/2026) só existem para quem tem relatorios.custos.ver, como nos R-02 e
// R-03: o custo é o custo_unit histórico das linhas vendidas (as devoluções, quando pedidas, tiram o custo devolvido),
// lucro = valor − custo e margem = lucro ÷ custo. A classe A, B ou C continua sendo pelo valor.

var opcoesClasse = []RelatorioOpcao{{"A", "Classe A"}, {"B", "Classe B"}, {"C", "Classe C"}}
var opcoesOrdenarPor = []RelatorioOpcao{{"quantidade", "Quantidade"}, {"valor_total", "Valor total"}}

// Limites da curva ABC, em porcentagem do total acumulado: A vai até 80% e B até 95%. É a única definição: a Curva ABC de vendas
// (em SQL, por sqlClasseCurva) e o Pareto de despesas (em Go, por ClasseCurva) classificam pelos mesmos números.
const (
	CurvaLimiteA = 80
	CurvaLimiteB = 95
)

// ClasseCurva dá a classe de um item do ranking: pos é a posição (1 = o maior), acum o valor acumulado até ele e total o valor
// de todos. A comparação é exata (acum×100 ≤ total×limite), sem arredondar a porcentagem. O primeiro do ranking é sempre A, mesmo
// que sozinho passe de 80% (pela regra pura ele cairia em C).
func ClasseCurva(pos int, acum, total decimal.Decimal) string {
	cem := decimal.NewFromInt(100)
	switch {
	case pos == 1 || acum.Mul(cem).LessThanOrEqual(total.Mul(decimal.NewFromInt(CurvaLimiteA))):
		return "A"
	case acum.Mul(cem).LessThanOrEqual(total.Mul(decimal.NewFromInt(CurvaLimiteB))):
		return "B"
	}
	return "C"
}

// sqlClasseCurva é o mesmo ClasseCurva em SQL, sobre as colunas pos, acum e total.
var sqlClasseCurva = fmt.Sprintf("CASE WHEN pos=1 OR acum*100<=total*%d THEN 'A' WHEN acum*100<=total*%d THEN 'B' ELSE 'C' END", CurvaLimiteA, CurvaLimiteB)

// maxMesesABC é o período máximo da curva ABC, contado de mês a mês (como na referência).
const maxMesesABC = 12

// maxPontosGrafico é o número de barras do gráfico de Pareto.
const maxPontosGrafico = 15

func clientesMaisCompram() *Def {
	return &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarClientesMaisCompram,
		Info: RelatorioInfo{ID: "clientes-que-mais-compram", Grupo: GrupoVendas, Titulo: "Clientes que mais compram", Descricao: "Uma linha por cliente, do que mais comprou para o que menos comprou. Filtro por loja, tipo, período, cliente, vendedor e situação.",
			OrdemPadrao: "quantidade", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"de", "Data da venda de", TipoData, nil}, {"ate", "Data da venda até", TipoData, nil},
				{"tipo", "Tipo", TipoEscolha, opcoesTipoPedido},
				{"cliente_id", "Cliente", TipoTexto, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil}, {"centro_custo_id", "Centro de custo", TipoTexto, nil}, {"situacao_id", "Situação", TipoTexto, nil},
				{"ordenar_por", "Ordenar por", TipoEscolha, opcoesOrdenarPor}, {"considerar_devolucoes", "Considerar trocas/devoluções", TipoEscolha, opcoesSimNao},
			}),
			Colunas: colunasDe([]colunaDef{
				{"cliente", "Cliente", TipoTexto, "lower(cliente)", true, false}, {"documento", "CPF/CNPJ", TipoTexto, "documento", true, false},
				{"quantidade", "Quantidade", TipoNumero, "qtd", true, false}, {"valor_total", "Valor total", TipoDinheiro, "valor", true, false},
				{"custo", "Custo", TipoDinheiro, ordemCusto, true, true}, {"lucro", "Lucro", TipoDinheiro, ordemLucro, true, true}, {"margem", "Markup", TipoNumero, ordemMargem, true, true}, {"margem_venda", "Margem", TipoNumero, ordemMargemVenda, true, true},
				{"aviso", "Aviso", TipoTexto, "", true, true},
			})}}
}

func curvaABCProdutos() *Def {
	d := &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarABC(true), ColunaProduto: "nome", ChaveProduto: "_item",
		Info: infoABC("curva-abc-produtos", "Curva ABC de produtos", "Do que mais vendeu para o que menos vendeu, com a classe A, B ou C. Filtro por loja, período, tipo, situação, canal e classe.", "Produto",
			[]filtroDef{
				{"de", "Período inicial", TipoData, nil}, {"ate", "Período final", TipoData, nil},
				{"tipo", "Tipo", TipoEscolha, opcoesTipoPedido}, {"canal_id", "Canal", TipoTexto, nil}, {"situacao_id", "Situação", TipoTexto, nil},
				{"classe", "Classe", TipoEscolha, opcoesClasse}, {"considerar_devolucoes", "Considerar devoluções", TipoEscolha, opcoesSimNao},
			})}

	return d
}

func curvaABCClientes() *Def {
	return &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarABC(false),
		Info: infoABC("curva-abc-clientes", "Curva ABC de clientes", "Do que mais comprou para o que menos comprou, com a classe A, B ou C. Filtro por loja, período, cliente, vendedor, situação e classe.", "Cliente",
			[]filtroDef{
				{"de", "Período inicial", TipoData, nil}, {"ate", "Período final", TipoData, nil},
				{"cliente_id", "Cliente", TipoTexto, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil}, {"situacao_id", "Situação", TipoTexto, nil},
				{"classe", "Classe", TipoEscolha, opcoesClasse}, {"considerar_devolucoes", "Considerar devoluções", TipoEscolha, opcoesSimNao},
			})}
}

// Ordenação das colunas de custo, sobre as colunas valor e custo da consulta (nos dois relatórios). A margem é nula sem custo.
const (
	ordemCusto       = "custo"
	ordemLucro       = "(valor-custo)"
	ordemMargem      = "((valor-custo)/nullif(custo,0))"
	ordemMargemVenda = "(CASE WHEN custo <> 0 THEN (valor-custo)/nullif(valor,0) END)"
)

// infoABC declara as colunas da curva. Ordenam o valor total (a curva é do maior para o menor; a ordem crescente
// inverte a lista, sem mudar as classes) e as colunas de custo, lucro e margem (só para quem pode vê-las).
func infoABC(id, titulo, descricao, rotulo string, filtros []filtroDef) RelatorioInfo {
	return RelatorioInfo{ID: id, Grupo: GrupoVendas, Titulo: titulo, Descricao: descricao, OrdemPadrao: "valor_total", OrdemDesc: true, AbreGerado: true,
		Filtros: filtrosDe(filtros),
		Colunas: colunasDe([]colunaDef{
			{"nome", rotulo, TipoTexto, "", true, false}, {"quantidade", "Quantidade", TipoNumero, "", true, false}, {"valor_unit", "Valor unitário", TipoDinheiro, "", true, false},
			{"valor_total", "Valor total", TipoDinheiro, "valor", true, false}, {"acumulado", "Valor acumulado", TipoDinheiro, "", true, false},
			{"porcentagem", "Porcentagem", TipoNumero, "", true, false}, {"pct_acumulada", "Porcentagem acumulada", TipoNumero, "", true, false},
			{"classe", "Classe", TipoSelo, "", true, false},
			{"custo", "Custo", TipoDinheiro, ordemCusto, true, true}, {"lucro", "Lucro", TipoDinheiro, ordemLucro, true, true}, {"margem", "Markup", TipoNumero, ordemMargem, true, true}, {"margem_venda", "Margem (%)", TipoNumero, ordemMargemVenda, true, true},
			{"sobra", "Margem (R$)", TipoDinheiro, "sobra", true, true},
			{"aviso", "Aviso", TipoTexto, "", true, true},
		})}
}

// validarPeriodoABC exige o período completo e de no máximo 12 meses (de mês a mês). Sem datas, vale o mês atual.
func validarPeriodoABC(c Consulta) error {
	de, ate := c.F["de"], c.F["ate"]
	if de == "" && ate == "" {
		return nil
	}
	if de == "" || ate == "" {
		return apperr.Invalid(map[string]string{"de": "Informe o período inicial e o final."})
	}
	d1, ok1 := br.DataISO(de)
	d2, ok2 := br.DataISO(ate)
	if !ok1 || !ok2 {
		return apperr.Invalid(map[string]string{"de": br.MsgDataFormato})
	}
	meses := (d2.Year()*12 + int(d2.Month())) - (d1.Year()*12 + int(d1.Month())) + 1
	if meses > maxMesesABC {
		return apperr.Invalid(map[string]string{"ate": fmt.Sprintf("O período vai de mês a mês e cobre no máximo %d meses.", maxMesesABC)})
	}
	return nil
}

// semFiltros devolve a consulta sem os filtros que o relatório trata sozinho (não vão para filtrosVenda).
func semFiltros(c Consulta, ids ...string) Consulta {
	f := make(map[string]string, len(c.F))
	for k, v := range c.F {
		f[k] = v
	}
	for _, id := range ids {
		delete(f, id)
	}
	c.F = f
	return c
}

// sqlDevolucaoCusto soma o custo das quantidades devolvidas da venda (só devoluções da mesma loja), como no Relatório de vendas.
const sqlDevolucaoCusto = ` LEFT JOIN LATERAL(SELECT sum(x.quantidade*i.custo_unit) custo FROM devolucoes d JOIN devolucao_itens x ON x.devolucao_id=d.id JOIN pedido_itens i ON i.pedido_id=p.id AND i.ordem=x.pedido_ordem WHERE d.pedido_id=p.id AND d.loja_id=p.loja_id)dc ON true`

// sqlVendasCliente devolve uma linha por venda com cliente: o valor é o do Relatório de vendas (total com frete) e o
// custo, o das linhas da venda; as devoluções, quando pedidas, tiram o valor e o custo devolvidos (só as da mesma loja).
func sqlVendasCliente(c Consulta, where []string) string {
	valor, custo := "p.total", "coalesce(ic.custo,0)"
	join := ` LEFT JOIN LATERAL(SELECT sum(x.quantidade*x.custo_unit) custo,bool_or(x.tipo='produto' AND x.custo_unit=0) sem_custo FROM pedido_itens x WHERE x.pedido_id=p.id)ic ON true`
	if c.F["considerar_devolucoes"] == "sim" {
		valor += "-coalesce(dv.valor,0)"
		custo += "-coalesce(dc.custo,0)"
		join += ` LEFT JOIN LATERAL(SELECT sum(d.valor) valor FROM devolucoes d WHERE d.pedido_id=p.id AND d.loja_id=p.loja_id)dv ON true` + sqlDevolucaoCusto
	}
	return `SELECT p.cliente_id chave,coalesce(nullif(cl.razao_social,''),cl.nome) nome,coalesce(cl.documento,'') documento,1 qtd,` + valor + ` valor,` + custo + ` custo,coalesce(ic.sem_custo,false) sem_custo
 FROM pedidos p JOIN situacoes_pedido s ON s.id=p.situacao_venda_id JOIN pessoas cl ON cl.id=p.cliente_id` + join + `
 WHERE ` + strings.Join(where, " AND ")
}

func filtrosVendaCliente(ctx context.Context, tx pgx.Tx, c Consulta) (*db.Condicoes, error) {
	b := &db.Condicoes{}
	return b, filtrosVenda(ctx, tx, c, b)
}

func rodarClientesMaisCompram(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b, err := filtrosVendaCliente(ctx, tx, c)
	if err != nil {
		return out, err
	}
	base := "WITH l AS (" + sqlVendasCliente(c, b.Onde) + "), r AS (SELECT chave,max(nome) cliente,max(documento) documento,sum(qtd)::int qtd,sum(valor) valor,sum(custo) custo,bool_or(sem_custo) sem_custo FROM l GROUP BY chave) "
	if err := tx.QueryRow(ctx, base+"SELECT count(*)::int FROM r", b.Args...).Scan(&out.Total); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	// A coluna escolhida manda; no empate valem o valor, a quantidade e o nome, para a ordem ser sempre a mesma.
	sql := base + fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT cliente,documento,qtd quantidade,round(valor,2) valor_total,round(custo,2) custo,round(valor-custo,2) lucro,round((valor-custo)*100/nullif(custo,0),2) margem,CASE WHEN custo <> 0 THEN round((valor-custo)*100/nullif(valor,0),2) END margem_venda,
 CASE WHEN sem_custo THEN 'sem custo' ELSE '' END aviso,
 row_number() OVER (ORDER BY %s %s NULLS LAST,valor DESC,qtd DESC,lower(cliente),chave) rn
 FROM r ORDER BY rn%s) r ORDER BY rn`, c.OrdemSQL, c.Direcao(), c.SQLJanela())
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, sql, b.Args)
	for _, l := range out.Linhas {
		l["documento"] = br.FormatDoc(l["documento"])
	}
	return out, err
}

// textosABC são as palavras de cada curva: o plural e o singular do item, e o verbo do título do gráfico.
type textosABC struct{ plural, singular, verboPlural, verboSingular string }

// rodarABC gera a curva de produtos (produtos=true) ou de clientes. A classe de cada linha sai da porcentagem acumulada
// do ranking inteiro: A até 80%, B até 95%, C o resto. O filtro de classe só esconde linhas; os cartões e as classes
// continuam os do conjunto todo.
func rodarABC(produtos bool) Runner {
	tx2 := textosABC{"clientes", "cliente", "compraram", "comprou"}
	if produtos {
		tx2 = textosABC{"produtos", "produto", "venderam", "vendeu"}
	}
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		var out Saida
		if err := validarPeriodoABC(c); err != nil {
			return out, err
		}
		var origem string
		var b *db.Condicoes
		var err error
		if produtos {
			modo := modoTodos
			switch c.F["tipo"] {
			case "produto":
				modo = modoProdutos
			case "servico":
				modo = modoServicos
			}
			cc := semFiltros(c, "tipo", "classe")
			if b, err = filtrosLinhas(ctx, tx, cc); err != nil {
				return out, err
			}
			origem = "SELECT item_id chave,produto nome,qtd,valor,custo,sem_custo FROM (" + sqlLinhas(modo, cc, b.Onde) + ") z"
		} else {
			cc := semFiltros(c, "classe")
			if b, err = filtrosVendaCliente(ctx, tx, cc); err != nil {
				return out, err
			}
			origem = "SELECT chave,nome,qtd,valor,custo,sem_custo FROM (" + sqlVendasCliente(cc, b.Onde) + ") z"
		}
		base := sqlRankingABC(origem)
		ca := db.NovasCondicoes().ComArgs(b.Args...)
		pc := ca.Param(c.F["classe"]) + "::text"
		args := ca.Args
		filtroClasse := "(" + pc + "='' OR classe=" + pc + ")"

		// x:ok sql: filtroClasse é literal com placeholder do filtro de classe ($n); base é o CTE montado com $n
		if err := tx.QueryRow(ctx, base+"SELECT count(*)::int FROM k WHERE "+filtroClasse, args...).Scan(&out.Total); err != nil {
			return out, err
		}
		if c.Exportar && out.Total > c.Limite {
			return out, nil
		}
		if !c.Exportar {
			if out.Cartoes, err = cartoesABC(ctx, tx, base, b.Args, tx2.plural); err != nil {
				return out, err
			}
			pontos := base + "SELECT nome,valor::text,round(acum*100/total,2)::text,classe FROM k WHERE " + filtroClasse + fmt.Sprintf(" ORDER BY pos LIMIT %d", maxPontosGrafico)
			if out.Grafico, err = graficoABC(ctx, tx, pontos, args, tx2); err != nil {
				return out, err
			}
		}
		// Sobra (LX-03): só para quem vê custos; a conta é a do Sobra por pedido (sqlSobra). Ordenar por ela não muda as classes.
		sobraChaves, sobraValores := []string{}, []string{}
		if c.VerCustos && pedeSobra(c) {
			if sobraChaves, sobraValores, err = sobraPorChave(ctx, tx, c, produtos); err != nil {
				return out, err
			}
		}
		pChaves, pValores := ca.Param(sobraChaves), ca.Param(sobraValores)
		args = ca.Args
		sb := fmt.Sprintf(", sb AS (SELECT t.chave,t.s::numeric sobra FROM unnest(%s::text[],%s::text[]) t(chave,s)), ks AS (SELECT k.*,sb.sobra FROM k LEFT JOIN sb ON sb.chave=k.chave::text) ", pChaves, pValores)
		// Pelo valor (padrão) a lista segue o ranking; por uma coluna de custo, ela manda e o ranking desempata.
		ordem := "pos"
		if !c.Desc {
			ordem = "pos DESC"
		}
		if c.OrdemSQL != "valor" {
			ordem = c.OrdemSQL + " " + c.Direcao() + " NULLS LAST,pos"
		}
		idProduto := ""
		if produtos {
			idProduto = "chave _item,"
		}
		sql := base + sb + fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT %snome,trim_scale(round(qtd,3)) quantidade,round(valor/nullif(qtd,0),2) valor_unit,round(valor,2) valor_total,
 round(acum,2) acumulado,round(valor*100/total,2) porcentagem,round(acum*100/total,2) pct_acumulada,classe,pos,
 round(custo,2) custo,round(valor-custo,2) lucro,round((valor-custo)*100/nullif(custo,0),2) margem,CASE WHEN custo <> 0 THEN round((valor-custo)*100/nullif(valor,0),2) END margem_venda,round(sobra,2) sobra,CASE WHEN sem_custo THEN 'sem custo' ELSE '' END aviso,
 row_number() OVER (ORDER BY %s) rn
 FROM ks WHERE %s ORDER BY rn%s) r ORDER BY rn`, idProduto, ordem, filtroClasse, c.SQLJanela())
		// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros; filtroClasse com $n
		out.Linhas, err = jsonLinhas(ctx, tx, sql, args)
		return out, err
	}
}

// sqlRankingABC soma por item, monta o ranking com acumulado, total e classe. A classe é a de sqlClasseCurva (a mesma do Pareto de
// despesas, ClasseCurva): comparação exata, sem arredondar a porcentagem. É a única definição de classe A, B e C: a Curva ABC, a
// contagem cíclica (EST-01), o Pareto de despesas e o estoque parado usam esta.
// origem devolve as colunas chave, nome, qtd, valor, custo e sem_custo.
func sqlRankingABC(origem string) string {
	return `WITH l AS (` + origem + `), g AS (SELECT chave,max(nome) nome,sum(qtd) qtd,sum(valor) valor,sum(custo) custo,bool_or(sem_custo) sem_custo FROM l GROUP BY chave HAVING sum(valor)>0),
 t AS (SELECT sum(valor) total FROM g),
 o AS (SELECT g.*,sum(valor) OVER w acum,row_number() OVER w pos FROM g WINDOW w AS (ORDER BY valor DESC,lower(nome),chave ROWS UNBOUNDED PRECEDING)),
 k AS (SELECT o.*,t.total,` + sqlClasseCurva + ` classe FROM o,t) `
}

// ClassesABCProdutos devolve a classe (A, B ou C) de cada produto vendido na loja nos últimos 12 meses, pela mesma curva do
// relatório «Curva ABC de produtos» (mesmas vendas, mesmo rateio, mesma regra de classe). Produto sem venda no período não
// aparece no mapa. Serve à contagem cíclica (EST-01); o estoque recebe esta função pelo app.go (relatorios importa estoque).
func ClassesABCProdutos(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (map[uuid.UUID]string, error) {
	hoje := br.HojeData()
	de := time.Date(hoje.Year(), hoje.Month()-time.Month(maxMesesABC-1), 1, 0, 0, 0, 0, hoje.Location())
	ate := br.FimMes(hoje)
	c := Consulta{F: map[string]string{"de": de.Format("2006-01-02"), "ate": ate.Format("2006-01-02")}, Lojas: []uuid.UUID{loja}, LojasFiltrar: true}
	b, err := filtrosLinhas(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	origem := "SELECT item_id chave,produto nome,qtd,valor,custo,sem_custo FROM (" + sqlLinhas(modoProdutos, c, b.Onde) + ") z"
	return classesDoRanking(ctx, tx, sqlRankingABC(origem)+"SELECT chave,classe FROM k", b.Args)
}

// ClassesABCClientes devolve a classe da curva ABC (A, B ou C) de cada cliente com venda entre de e ate (AAAA-MM-DD), pelas mesmas
// regras do relatório «Curva ABC de clientes» (todas as lojas, vendas que lançam financeiro, sem considerar devoluções).
// Quem chama confere a permissão: o mapa da carteira do CRM de campo usa esta função em vez de refazer a conta.
func ClassesABCClientes(ctx context.Context, tx pgx.Tx, de, ate string) (map[uuid.UUID]string, error) {
	c := Consulta{F: map[string]string{"de": de, "ate": ate}}
	b, err := filtrosVendaCliente(ctx, tx, c)
	if err != nil {
		return nil, err
	}
	base := sqlRankingABC("SELECT chave,nome,qtd,valor,custo,sem_custo FROM (" + sqlVendasCliente(c, b.Onde) + ") z")
	return classesDoRanking(ctx, tx, base+"SELECT chave,classe FROM k", b.Args)
}

// classesDoRanking lê (chave, classe) do ranking ABC: o que ClassesABCProdutos e ClassesABCClientes devolvem.
func classesDoRanking(ctx context.Context, tx pgx.Tx, sql string, args []any) (map[uuid.UUID]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var classe string
		if err := rows.Scan(&id, &classe); err != nil {
			return nil, err
		}
		out[id] = classe
	}
	return out, rows.Err()
}

// cartoesABC monta os quatro cartões: uma classe por cartão (valor, quantidade de itens e porcentagem do valor, que o
// web desenha como anel), o total e, para quem vê custos, o custo total e o lucro, sempre sobre o conjunto todo.
func cartoesABC(ctx context.Context, tx pgx.Tx, base string, args []any, plural string) ([]RelatorioCartao, error) {
	rows, err := tx.Query(ctx, base+"SELECT classe,count(*)::int,coalesce(sum(qtd),0)::text,coalesce(sum(valor),0)::text,coalesce(sum(custo),0)::text,bool_or(sem_custo) FROM k GROUP BY classe", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type soma struct {
		n          int
		qtd, valor decimal.Decimal
	}
	por := map[string]soma{}
	total := soma{}
	custo := decimal.Zero
	sem := false
	for rows.Next() {
		var classe, q, v, ct string
		var n int
		var s bool
		if err := rows.Scan(&classe, &n, &q, &v, &ct, &s); err != nil {
			return nil, err
		}
		qd := num.DecOuZero(q)
		vd := num.DecOuZero(v)
		cd := num.DecOuZero(ct)
		custo, sem = custo.Add(cd), sem || s
		por[classe] = soma{n, qd, vd}
		total = soma{total.n + n, total.qtd.Add(qd), total.valor.Add(vd)}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]RelatorioCartao, 0, 6)
	for _, cl := range []string{"A", "B", "C"} {
		s := por[cl]
		pct := decimal.Zero
		if !total.valor.IsZero() {
			pct = s.valor.Mul(decimal.NewFromInt(100)).Div(total.valor).Round(2)
		}
		out = append(out, RelatorioCartao{Rotulo: "Curva " + cl, Valor: s.valor.StringFixed(2), Tipo: "dinheiro", Percentual: pct.StringFixed(2),
			Detalhe: fmt.Sprintf("qtd. %d · %s%% do valor", s.n, br.Moeda(pct.StringFixed(2)))})
	}
	out = append(out, RelatorioCartao{Rotulo: "Total", Valor: total.valor.StringFixed(2), Tipo: "dinheiro",
		Detalhe: fmt.Sprintf("%d %s · quantidade total %s", total.n, plural, total.qtd.Round(3).String())})
	aviso := ""
	if sem {
		aviso = " · Há itens sem custo"
	}
	lucro := total.valor.Sub(custo)

	detalhe := detalheLucro(total.valor, custo)

	out = append(out,
		RelatorioCartao{Rotulo: "Custo total", Valor: custo.StringFixed(2), Tipo: "dinheiro", Detalhe: "custo das vendas" + aviso, Custo: true},
		RelatorioCartao{Rotulo: "Lucro", Valor: lucro.StringFixed(2), Tipo: "dinheiro", Detalhe: detalhe + aviso, Custo: true})
	return out, nil
}

// graficoABC lê as barras do gráfico de Pareto: os primeiros itens do ranking, com o valor e a porcentagem acumulada.
func graficoABC(ctx context.Context, tx pgx.Tx, sql string, args []any, t textosABC) (*RelatorioGrafico, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	g := &RelatorioGrafico{Pontos: []RelatorioPonto{}}
	for rows.Next() {
		var p RelatorioPonto
		var v string
		if err := rows.Scan(&p.Rotulo, &v, &p.Acumulado, &p.Classe); err != nil {
			return nil, err
		}
		vd := num.DecOuZero(v)
		p.Valor = vd.StringFixed(2)
		g.Pontos = append(g.Pontos, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	g.Titulo = fmt.Sprintf("Os %d %s que mais %s", len(g.Pontos), t.plural, t.verboPlural)
	if len(g.Pontos) == 1 {
		g.Titulo = fmt.Sprintf("O %s que mais %s", t.singular, t.verboSingular)
	}
	g.Subtitulo = "Barras com o valor total de cada " + t.singular + "; a linha mostra o percentual acumulado"
	return g, nil
}
