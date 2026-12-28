package relatorios

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/tags"
)

// Produtos vendidos, Itens vendidos e Serviços prestados (prints 519–528): leem as linhas de pedido_itens das vendas
// concretizadas, com os mesmos filtros de venda do Relatório de vendas (filtrosVenda).
//
// Cada linha leva a sua parte do desconto e do frete do pedido, proporcional ao subtotal. Assim as linhas de uma venda
// somam exatamente o total dela. Itens vendidos não leva frete (como na referência) e fecha com o Relatório de vendas com
// «Considerar frete: Não». Serviços prestados também não leva frete; Produtos vendidos leva (padrão Sim) a parte dos produtos.

type modoItens int

const (
	modoProdutos modoItens = iota
	modoServicos
	modoTodos
)

var opcoesTipoPedido = []RelatorioOpcao{{"produto", "Produtos"}, {"servico", "Serviços"}}
var opcoesSimNao = []RelatorioOpcao{{"sim", "Sim"}, {"nao", "Não"}}

type filtroDef struct {
	id, rotulo, tipo string
	opcoes           []RelatorioOpcao
}

func filtrosDe(defs []filtroDef) []RelatorioFiltro {
	out := make([]RelatorioFiltro, len(defs))
	for i, f := range defs {
		out[i] = RelatorioFiltro{ID: f.id, Rotulo: f.rotulo, Tipo: f.tipo, Opcoes: f.opcoes}
	}
	return out
}

type colunaDef struct {
	id, titulo, tipo, ordem string
	padrao, custo           bool
}

func colunasDe(defs []colunaDef) []RelatorioColuna {
	out := make([]RelatorioColuna, len(defs))
	for i, c := range defs {
		out[i] = RelatorioColuna{ID: c.id, Titulo: c.titulo, Tipo: c.tipo, Ordem: c.ordem, Padrao: c.padrao, Custo: c.custo}
	}
	return out
}

func produtosVendidos() *Def {
	return &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarAgregado(modoProdutos), ColunaProduto: "produto", ChaveProduto: "_item",
		Info: RelatorioInfo{ID: "produtos-vendidos", Grupo: GrupoVendas, Titulo: "Produtos vendidos", Descricao: "Uma linha por produto. Filtro por loja, cliente, produto, tipo, período, grupo, vendedor e situação.",
			OrdemPadrao: "quantidade", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"de", "Data da venda de", TipoData, nil}, {"ate", "Data da venda até", TipoData, nil}, {"entrega_de", "Data de entrega de", TipoData, nil}, {"entrega_ate", "Data de entrega até", TipoData, nil},
				{"tipo", "Tipo", TipoEscolha, opcoesTipoPedido},
				{"cliente_id", "Cliente", TipoTexto, nil}, {"grupo_id", "Grupo", TipoTexto, nil}, {"item_id", "Produto", TipoTexto, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil},
				{"situacao_id", "Situação", TipoTexto, nil}, {"canal_id", "Canal", TipoTexto, nil}, {"fornecedor_id", "Fornecedor", TipoTexto, nil}, {"tag_id", "Tag do produto", TipoTexto, nil}, {"centro_custo_id", "Centro de custo", TipoTexto, nil},
				{"considerar_frete", "Considerar frete", TipoEscolha, opcoesSimNao}, {"considerar_devolucoes", "Considerar devoluções", TipoEscolha, opcoesSimNao},
			}),
			Colunas: colunasDe([]colunaDef{
				{"produto", "Produto", TipoTexto, "produto", true, false}, {"quantidade", "Quantidade", TipoNumero, "qtd", true, false},
				{"custo_medio", "Custo médio", TipoDinheiro, "custo_medio", true, true}, {"custo_total", "Custo total", TipoDinheiro, "custo", true, true},
				{"valor_total", "Valor total", TipoDinheiro, "valor", true, false}, {"lucro", "Lucro", TipoDinheiro, "lucro", true, true},
				{"aviso", "Aviso", TipoTexto, "", true, true},
				{"codigo", "Cód. interno", TipoTexto, "codigo", false, false}, {"barras", "Cód. de barra", TipoTexto, "barras", false, false},
				{"valor_medio", "Valor médio", TipoDinheiro, "valor_medio", false, false}, {"desconto", "Desconto", TipoDinheiro, "desconto", false, false}, {"frete", "Frete", TipoDinheiro, "frete", false, false},
			})}}
}

func servicosPrestados() *Def {
	return &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarAgregado(modoServicos), ColunaProduto: "produto", ChaveProduto: "_item",
		Info: RelatorioInfo{ID: "servicos-prestados", Grupo: GrupoVendas, Titulo: "Serviços prestados", Descricao: "Uma linha por serviço. Filtro por loja, cliente, serviço, tipo, período, vendedor e situação.",
			OrdemPadrao: "quantidade", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"de", "Data da venda de", TipoData, nil}, {"ate", "Data da venda até", TipoData, nil},
				{"tipo", "Tipo", TipoEscolha, opcoesTipoPedido},
				{"cliente_id", "Cliente", TipoTexto, nil}, {"servico_id", "Serviço", TipoTexto, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil}, {"situacao_id", "Situação", TipoTexto, nil},
			}),
			Colunas: colunasDe([]colunaDef{
				{"produto", "Serviço", TipoTexto, "produto", true, false}, {"quantidade", "Quantidade", TipoNumero, "qtd", true, false},
				{"custo_medio", "Custo médio", TipoDinheiro, "custo_medio", true, true}, {"custo_total", "Custo total", TipoDinheiro, "custo", true, true},
				{"valor_total", "Valor total", TipoDinheiro, "valor", true, false}, {"lucro", "Lucro", TipoDinheiro, "lucro", true, true},
				{"codigo", "Cód. interno", TipoTexto, "codigo", false, false},
				{"valor_medio", "Valor médio", TipoDinheiro, "valor_medio", false, false}, {"desconto", "Desconto", TipoDinheiro, "desconto", false, false},
			})}}
}

func itensVendidos() *Def {
	return &Def{Perms: []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarItensVendidos, ColunaProduto: "produto", ChaveProduto: "_item",
		Info: RelatorioInfo{ID: "itens-vendidos", Grupo: GrupoVendas, Titulo: "Itens vendidos", Descricao: "Uma linha por item: data, cliente, produto, quantidade e valor, por cliente ou por venda. Mesmos filtros de produtos vendidos.",
			OrdemPadrao: "data", AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"agrupar", "Agrupar", TipoEscolha, []RelatorioOpcao{{"cliente", "Por cliente"}, {"venda", "Por venda"}}},
				{"de", "Data da venda de", TipoData, nil}, {"ate", "Data da venda até", TipoData, nil}, {"entrega_de", "Data de entrega de", TipoData, nil}, {"entrega_ate", "Data de entrega até", TipoData, nil},
				{"tipo", "Tipo", TipoEscolha, opcoesTipoPedido},
				{"cliente_id", "Cliente", TipoTexto, nil}, {"grupo_id", "Grupo", TipoTexto, nil}, {"item_id", "Produto", TipoTexto, nil}, {"vendedor_id", "Vendedor", TipoPessoa, nil},
				{"situacao_id", "Situação", TipoTexto, nil}, {"canal_id", "Canal", TipoTexto, nil}, {"fornecedor_id", "Fornecedor", TipoTexto, nil}, {"tag_id", "Tag do produto", TipoTexto, nil}, {"centro_custo_id", "Centro de custo", TipoTexto, nil},
			}),
			Colunas: colunasDe([]colunaDef{
				{"data", "Data", TipoData, "data", true, false}, {"numero", "Nº da venda", TipoNumero, "numero", true, false}, {"produto", "Produto", TipoTexto, "produto", true, false},
				{"quantidade", "Quantidade", TipoNumero, "qtd", true, false}, {"valor_unit", "Valor unitário", TipoDinheiro, "valor_unit", true, false}, {"valor_total", "Valor total", TipoDinheiro, "valor", true, false},
				{"cliente", "Cliente", TipoTexto, "cliente", false, false}, {"codigo", "Cód. interno", TipoTexto, "codigo", false, false}, {"barras", "Cód. de barra", TipoTexto, "barras", false, false},
				{"vendedor", "Vendedor", TipoTexto, "vendedor", false, false}, {"loja", "Loja", TipoTexto, "loja", false, false},
			})}}
}

// idsFiltroItem são os filtros que olham o item (produto, serviço, grupo, fornecedor).
var idsFiltroItem = []string{"item_id", "servico_id", "grupo_id", "fornecedor_id", "tag_id"}

// filtrosItem aplica os filtros que olham o item, já conferidos sob RLS.
func filtrosItem(ctx context.Context, tx pgx.Tx, c Consulta, b *db.Condicoes) error {
	for _, id := range idsFiltroItem {
		v := c.F[id]
		if v == "" {
			continue
		}
		if err := confereTexto(ctx, tx, v, id); err != nil {
			return err
		}
		switch id {
		case "item_id", "servico_id":
			b.Add("(x.item_id=? OR i.pai_id=?)", v)
		case "grupo_id":
			// Inclui o grupo e todos os subgrupos abaixo dele, em qualquer nível (a API aceita pai de pai).
			b.Add("i.grupo_id IN (WITH RECURSIVE d(id) AS (SELECT CAST(? AS uuid) UNION SELECT g.id FROM grupos_produtos g JOIN d ON g.pai_id=d.id) SELECT id FROM d)", v)
		case "tag_id": // a variação conta pela tag do produto pai
			b.Add(tags.Item.Existe("coalesce(i.pai_id,i.id)", "CAST(? AS uuid)"), v)
		case "fornecedor_id":
			b.Add("EXISTS(SELECT 1 FROM item_fornecedores fo WHERE fo.item_id IN (i.id,i.pai_id) AND fo.fornecedor_id=?)", v)
		}
	}
	return nil
}

// sqlLinhas devolve a consulta das linhas de item: uma por pedido_itens, com a quantidade, o valor, o custo, o desconto
// e o frete já ajustados (parte do desconto e do frete do pedido, e devoluções quando pedidas).
func sqlLinhas(modo modoItens, c Consulta, where []string) string {
	fator := "(CASE WHEN ps.s>0 THEN x.subtotal/ps.s ELSE 0 END)"
	descPed := "(ps.s+p.frete-p.total)"
	valor := "x.subtotal-" + fator + "*" + descPed
	qtd, custo := "x.quantidade", "x.quantidade*x.custo_unit"
	join := ""
	if modo == modoProdutos && c.F["considerar_frete"] != "nao" {
		valor += "+" + fator + "*p.frete"
	}
	if modo != modoServicos && c.F["considerar_devolucoes"] == "sim" {
		// Devoluções só contam na mesma loja da venda, como no Relatório de vendas.
		join = ` LEFT JOIN LATERAL(SELECT sum(di.quantidade) q,sum(di.valor) v FROM devolucoes d JOIN devolucao_itens di ON di.devolucao_id=d.id WHERE d.pedido_id=p.id AND d.loja_id=p.loja_id AND di.pedido_ordem=x.ordem)dv ON true`
		qtd = "x.quantidade-coalesce(dv.q,0)"
		custo = "(x.quantidade-coalesce(dv.q,0))*x.custo_unit"
		valor = "(" + valor + ")-coalesce(dv.v,0)"
	}
	tipo := "x.tipo IN ('produto','servico')"
	switch modo {
	case modoProdutos:
		tipo = "x.tipo='produto'"
	case modoServicos:
		tipo = "x.tipo='servico'"
	}
	semCusto := "false"
	if modo != modoServicos {
		semCusto = "(x.tipo='produto' AND x.custo_unit=0)" // serviço não tem custo a avisar
	}
	return `SELECT p.id pedido_id,p.numero_venda numero,coalesce(p.data_venda::text,'') data,p.cliente_id,
 coalesce(nullif(cl.razao_social,''),cl.nome,'Consumidor') cliente,coalesce(vd.nome,'') vendedor,lj.nome loja,x.ordem,x.item_id,i.nome produto,i.codigo,coalesce(i.codigo_barras,'') barras,
 x.valor_unit,` + qtd + ` qtd,` + custo + ` custo,` + valor + ` valor,
 (x.quantidade*x.valor_unit-x.subtotal)+` + fator + `*` + descPed + ` desconto,` + fator + `*p.frete frete,` + semCusto + ` sem_custo
 FROM pedido_itens x JOIN pedidos p ON p.id=x.pedido_id JOIN situacoes_pedido s ON s.id=p.situacao_venda_id JOIN lojas lj ON lj.id=p.loja_id JOIN itens i ON i.id=x.item_id
 LEFT JOIN pessoas cl ON cl.id=p.cliente_id LEFT JOIN funcionarios vd ON vd.id=p.vendedor_id
 LEFT JOIN LATERAL(SELECT sum(y.subtotal) s FROM pedido_itens y WHERE y.pedido_id=p.id)ps ON true` + join + `
 WHERE ` + tipo + ` AND ` + strings.Join(where, " AND ")
}

func filtrosLinhas(ctx context.Context, tx pgx.Tx, c Consulta) (*db.Condicoes, error) {
	b := &db.Condicoes{}
	if err := filtrosVenda(ctx, tx, c, b); err != nil {
		return nil, err
	}
	if err := filtrosItem(ctx, tx, c, b); err != nil {
		return nil, err
	}
	return b, nil
}

func rodarAgregado(modo modoItens) Runner {
	rotulos := [2]string{"produtos vendidos no período", "serviços prestados no período"}
	custos := [2]string{"custo dos produtos vendidos", "custo dos serviços prestados"}
	valores := [2]string{"valor total das vendas", "valor total dos serviços"}
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		var out Saida
		b, err := filtrosLinhas(ctx, tx, c)
		if err != nil {
			return out, err
		}
		base := "WITH l AS (" + sqlLinhas(modo, c, b.Onde) + "), g AS (SELECT item_id,produto,codigo,barras,sum(qtd) qtd,sum(custo) custo,sum(valor) valor,sum(desconto) desconto,sum(frete) frete,bool_or(sem_custo) sem_custo FROM l GROUP BY item_id,produto,codigo,barras) "
		var qtd, custo, valor decimal.Decimal
		var sem bool
		if err := tx.QueryRow(ctx, base+"SELECT (SELECT count(*) FROM g)::int,coalesce(sum(qtd),0),coalesce(sum(custo),0),coalesce(sum(valor),0),coalesce(bool_or(sem_custo),false) FROM g", b.Args...).Scan(&out.Total, &qtd, &custo, &valor, &sem); err != nil {
			return out, err
		}
		if c.Exportar && out.Total > c.Limite {
			return out, nil
		}
		aviso := ""
		if sem {
			aviso = " · Há itens sem custo"
		}
		i := int(modo)
		out.Cartoes = []RelatorioCartao{
			{Rotulo: "Quantidade", Valor: qtd.Round(3).String(), Detalhe: rotulos[i], Tipo: "numero"},
			{Rotulo: "Custo total", Valor: custo.StringFixed(2), Detalhe: custos[i] + aviso, Tipo: "dinheiro", Custo: true},
			{Rotulo: "Valor total", Valor: valor.StringFixed(2), Detalhe: valores[i], Tipo: "dinheiro"},
			{Rotulo: "Lucro", Valor: valor.Sub(custo).StringFixed(2), Detalhe: "valores já confirmados" + aviso, Tipo: "dinheiro", Custo: true},
		}
		sql := base + fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT item_id _item,produto,codigo,barras,trim_scale(round(qtd,3)) quantidade,round(custo/nullif(qtd,0),2) custo_medio,round(custo,2) custo_total,
 round(valor,2) valor_total,round(valor/nullif(qtd,0),2) valor_medio,round(valor-custo,2) lucro,round(desconto,2) desconto,round(frete,2) frete,CASE WHEN sem_custo THEN 'sem custo' ELSE '' END aviso,
 row_number() OVER (ORDER BY %s %s,produto,item_id) rn
 FROM (SELECT g.*,custo/nullif(qtd,0) custo_medio,valor/nullif(qtd,0) valor_medio,valor-custo lucro FROM g) g ORDER BY rn%s) r ORDER BY rn`, c.OrdemSQL, c.Direcao(), c.SQLJanela())
		// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
		out.Linhas, err = jsonLinhas(ctx, tx, sql, b.Args)
		return out, err
	}
}

// rodarItensVendidos lista as linhas por cliente (padrão) ou por venda. Na tela a página é de grupos; no arquivo vai uma
// linha por item, na ordem dos grupos.
func rodarItensVendidos(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b, err := filtrosLinhas(ctx, tx, c)
	if err != nil {
		return out, err
	}
	// gk é a chave do grupo; gt e gs, o título e o complemento; gord, a ordem dos grupos. Tudo texto fixo, sem valores do usuário.
	gk, gt, gs, gord := "coalesce(cliente_id::text,'')", "cliente", "''", "lower(max(gt)),gk"
	if c.F["agrupar"] == "venda" {
		gk, gt, gs, gord = "pedido_id::text", "'Venda '||numero", "data||'|'||cliente", "max(numero) DESC,max(loja),gk"
	}
	base := "WITH l AS (" + sqlLinhas(modoTodos, c, b.Onde) + "), k AS (SELECT l.*," + gk + " gk," + gt + " gt," + gs + " gs FROM l) "
	campos := `item_id _item,data,numero,produto,trim_scale(round(qtd,3)) quantidade,round(valor_unit,2) valor_unit,round(valor,2) valor_total,cliente,codigo,barras,vendedor,loja`
	dir := c.Direcao()
	ordemLinha := fmt.Sprintf("%s %s,numero %s,ordem", c.OrdemSQL, dir, dir)

	if c.Exportar {
		if err := tx.QueryRow(ctx, base+"SELECT count(*)::int FROM k", b.Args...).Scan(&out.Total); err != nil {
			return out, err
		}
		if out.Total > c.Limite {
			return out, nil
		}
		sql := base + fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT %s,row_number() OVER (ORDER BY %s,%s) rn FROM k) r ORDER BY rn LIMIT %d`,
			campos, ordemGrupoLinha(c), ordemLinha, c.Limite)
		// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
		out.Linhas, err = jsonLinhas(ctx, tx, sql, b.Args)
		return out, err
	}

	if err := tx.QueryRow(ctx, base+"SELECT count(DISTINCT gk)::int FROM k", b.Args...).Scan(&out.Total); err != nil {
		return out, err
	}
	// x:ok sql: gord é literal fixo escolhido na função (texto sem valores do usuário); janela por inteiros
	rows, err := tx.Query(ctx, base+fmt.Sprintf("SELECT gk,max(gt),max(gs),count(*)::int,coalesce(sum(qtd),0)::text,coalesce(sum(valor),0)::text FROM k GROUP BY gk ORDER BY %s%s", gord, c.SQLJanela()), b.Args...)
	if err != nil {
		return out, err
	}
	var chaves []string
	porChave := map[string]int{}
	for rows.Next() {
		var chave, titulo, sub, q, total string
		var n int
		if err := rows.Scan(&chave, &titulo, &sub, &n, &q, &total); err != nil {
			rows.Close()
			return out, err
		}
		qd := num.DecOuZero(q)
		td := num.DecOuZero(total)
		porChave[chave] = len(out.Grupos)
		chaves = append(chaves, chave)
		out.Grupos = append(out.Grupos, GrupoSaida{Titulo: titulo, Subtitulo: subtituloGrupo(sub), Itens: n, Quantidade: qd.Round(3).String(), Total: td.StringFixed(2), Linhas: []map[string]string{}})
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(chaves) == 0 {
		return out, err
	}
	ca := db.NovasCondicoes().ComArgs(b.Args...)
	pChaves := ca.Param(chaves)
	args := ca.Args
	sql := base + fmt.Sprintf(`SELECT to_jsonb(r) FROM (SELECT gk,%s,row_number() OVER (ORDER BY array_position(%s::text[],gk),%s) rn FROM k WHERE gk = ANY(%s::text[])) r ORDER BY rn`, campos, pChaves, ordemLinha, pChaves)
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	linhas, err := jsonLinhas(ctx, tx, sql, args)
	if err != nil {
		return out, err
	}
	for _, l := range linhas {
		g := &out.Grupos[porChave[l["gk"]]]
		g.Linhas = append(g.Linhas, l)
	}
	return out, nil
}

// ordemGrupoLinha ordena as linhas do arquivo pelos grupos, na mesma ordem da tela.
func ordemGrupoLinha(c Consulta) string {
	if c.F["agrupar"] == "venda" {
		return "numero DESC,loja,gk"
	}
	return "lower(gt),gk"
}

// subtituloGrupo formata o complemento «AAAA-MM-DD|cliente» do grupo por venda como «dd/mm/aaaa · cliente».
func subtituloGrupo(s string) string {
	data, cliente, ok := strings.Cut(s, "|")
	if !ok {
		return s
	}
	if t, ok := br.DataISO(data); ok {
		data = br.DataBRDe(t)
	}
	return data + " · " + cliente
}
