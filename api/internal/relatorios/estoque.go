package relatorios

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/estoque/reserva"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

// Posição de estoque, Movimentações de estoque e Cotações (prints 592–601; Cotações só tem o texto do cartão).
//
// A posição reaproveita as condições da lista de produtos (itens.ListaSQL): o mesmo filtro de loja, grupo, fornecedor, ativo
// e situação de estoque, e o mesmo saldo (a soma das lojas do filtro, que são só as do usuário quando ele é restrito; produto
// com variações soma as variações). O custo é o custo final do cadastro (custo + despesas acessórias + outras despesas), como
// na lista. Saldo negativo entra com sinal e abate o custo total (−56 × 16,72 = −936,32).
//
// As movimentações resumem estoque_movimentos por produto (as variações somam no pai): Saldo = Est. anterior + Entrada − Saída.
// Datas em horário de Brasília. Cotações lê as mesmas tabelas e a mesma situação da lista de Cotações do Estoque.

var (
	opcoesSituacaoEstoque = []RelatorioOpcao{{"abaixo_minimo", "Abaixo do mínimo"}, {"zerado", "Zerado"}, {"negativo", "Negativo"}, {"acima_maximo", "Acima do máximo"},
		{"com_estoque", "Com estoque"}, {"sem_estoque", "Menor ou igual a zero"}, {"minimo_alcancado", "Mínimo alcançado"}, {"maximo_alcancado", "Máximo alcançado"}}
	opcoesSituacaoCotacao = []RelatorioOpcao{{"rascunho", "Rascunho"}, {"aguardando", "Aguardando resposta"}, {"respondida", "Respondida"}, {"compra_gerada", "Compra gerada"}}
)

// saldoDoItemSQL escolhe as linhas de saldo do produto i (alias): ele mesmo ou as variações (alias x = itens do saldo).
const saldoDoItemSQL = `((x.id=i.id AND NOT i.possui_variacoes) OR x.pai_id=i.id) AND x.deleted_at IS NULL`

// saldoDosItens lê as linhas de saldo do produto `i` (ele mesmo ou as variações) nas lojas do filtro ($2 loja, $3 lojas do usuário).
const saldoDosItens = ` FROM item_lojas il JOIN itens x ON x.id=il.item_id WHERE ` + saldoDoItemSQL + `
 AND ($2::uuid IS NULL OR il.loja_id=$2::uuid) AND ($3::uuid[] IS NULL OR il.loja_id=ANY($3))`

func filtrosEstoque(movimentos bool) []RelatorioFiltro {
	defs := []filtroDef{}
	if movimentos {
		defs = append(defs, filtroDef{"de", "Período de", TipoData, nil}, filtroDef{"ate", "Período até", TipoData, nil})
	}
	defs = append(defs, filtroDef{"nome", "Nome do produto", TipoTexto, nil}, filtroDef{"codigo", "Código", TipoTexto, nil})
	if !movimentos {
		defs = append(defs, filtroDef{"ativo", "Ativo", TipoEscolha, opcoesSimNao}, filtroDef{"posicao_em", "Posição em", TipoData, nil})
	}
	return filtrosDe(append(defs, filtroDef{"situacao_estoque", "Situação em estoque", TipoEscolha, opcoesSituacaoEstoque},
		filtroDef{"grupo_id", "Grupo", TipoTexto, nil}, filtroDef{"fornecedor_id", "Fornecedor", TipoTexto, nil}, filtroDef{"tag_id", "Tag", TipoTexto, nil}))
}

func posicaoEstoque() *Def {
	return &Def{Perms: []string{"relatorios.estoque.ver", "itens.produtos.ver"}, AceitaLoja: true, Run: rodarPosicao, Dinamicas: posicaoColunasDinamicas,
		Info: RelatorioInfo{ID: "estoque", Grupo: GrupoEstoque, Titulo: "Estoque", Descricao: "Saldo e valores de cada produto nas lojas do filtro, com o custo e o valor de venda por tabela de preço.",
			OrdemPadrao: "nome", AbreGerado: true, Filtros: filtrosEstoque(false),
			Colunas: colunasDe([]colunaDef{
				{"codigo", "Cód. interno", TipoTexto, "codigo", true, false}, {"nome", "Nome", TipoTexto, "lower(nome)", true, false}, {"barras", "Cód. barra", TipoTexto, "barras", true, false},
				{"unidade", "Unidade", TipoTexto, "unidade", true, false}, {"estoque", "Estoque", TipoNumero, "estoque", true, false},
				{"minimo", "Estoque mín.", TipoNumero, "minimo", true, false}, {"maximo", "Estoque máx.", TipoNumero, "maximo", true, false},
				{"custo_unit", "Custo unit.", TipoDinheiro, "custo_unit", true, true}, {"custo_total", "Custo total", TipoDinheiro, "custo_total", true, true},
				{"diferenca", "Diferença", TipoNumero, "diferenca", false, false},
			})}}
}

func movimentacoesEstoque() *Def {
	return &Def{Perms: []string{"relatorios.estoque.ver", "estoque.movimentacoes.ver"}, AceitaLoja: true, Run: rodarMovimentacoes,
		Info: RelatorioInfo{ID: "movimentacoes-estoque", Grupo: GrupoEstoque, Titulo: "Movimentações de estoque", Descricao: "Estoque anterior, entradas, saídas e saldo de cada produto no período.",
			OrdemPadrao: "nome", AbreGerado: true, Filtros: filtrosEstoque(true),
			Colunas: colunasDe([]colunaDef{
				{"codigo", "Cód. interno", TipoTexto, "codigo", true, false}, {"nome", "Nome", TipoTexto, "lower(nome)", true, false}, {"barras", "Cód. barra", TipoTexto, "barras", true, false},
				{"ncm", "NCM", TipoTexto, "ncm", true, false}, {"anterior", "Est. anterior", TipoNumero, "anterior", true, false}, {"entrada", "Entrada", TipoNumero, "entrada", true, false},
				{"saida", "Saída", TipoNumero, "saida", true, false}, {"saldo", "Saldo", TipoNumero, "saldo", true, false}, {"unidade", "Unidade", TipoTexto, "unidade", true, false},
				{"custo_medio", "Custo médio", TipoDinheiro, "custo_medio", true, true},
			})}}
}

func cotacoesRelatorio() *Def {
	return &Def{Perms: []string{"relatorios.estoque.ver", "estoque.cotacoes.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarCotacoes,
		Info: RelatorioInfo{ID: "cotacoes", Grupo: GrupoEstoque, Titulo: "Cotações", Descricao: "Cotações de compra do período, com os fornecedores consultados e quantos já responderam.",
			OrdemPadrao: "data", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{
				{"de", "Período de", TipoData, nil}, {"ate", "Período até", TipoData, nil}, {"fornecedor_id", "Fornecedor", TipoTexto, nil}, {"item_id", "Produto", TipoTexto, nil},
				{"numero", "Número", TipoTexto, nil}, {"situacao", "Situação", TipoEscolha, opcoesSituacaoCotacao},
			}),
			Colunas: colunasDe([]colunaDef{
				{"numero", "Número", TipoNumero, "numero", true, false}, {"data", "Data", TipoData, "d", true, false}, {"prazo", "Prazo", TipoData, "prazo", true, false},
				{"fornecedores", "Fornecedores", TipoTexto, "lower(fornecedores)", true, false}, {"itens", "Produtos", TipoNumero, "itens", true, false},
				{"respostas", "Respostas", TipoTexto, "respondidos", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false}, {"loja", "Loja", TipoTexto, "loja", false, false},
			})}}
}

// posicaoColunasDinamicas: uma coluna por tabela de preço e, só quando alguma loja da empresa reserva estoque (OE-32), as colunas
// Reservado e Disponível (desmarcadas: o relatório não muda sem o usuário escolher). Sem reserva, nada aparece.
func posicaoColunasDinamicas(ctx context.Context, tx pgx.Tx) ([]RelatorioColuna, error) {
	cols, err := tabelasPrecoColunas(ctx, tx)
	if err != nil {
		return nil, err
	}
	var localizacao bool // «Localização de estoque»: a coluna só existe com a chave ligada
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT config->'localizacao' = 'true'::jsonb FROM estoque_config), false)`).Scan(&localizacao); err != nil {
		return nil, err
	}
	if localizacao {
		cols = append([]RelatorioColuna{{ID: "localizacao", Titulo: "Localização", Tipo: TipoTexto, Padrao: true}}, cols...)
	}
	ativa, err := reserva.EmpresaReserva(ctx, tx)
	if err != nil || !ativa {
		return cols, err
	}
	return append([]RelatorioColuna{{ID: "reservado", Titulo: "Reservado", Tipo: TipoNumero}, {ID: "disponivel", Titulo: "Disponível", Tipo: TipoNumero}}, cols...), nil
}

// tabelasPrecoColunas dá uma coluna de valor de venda unitário por tabela de preço ativa (marcadas, como na referência).
func tabelasPrecoColunas(ctx context.Context, tx pgx.Tx) ([]RelatorioColuna, error) {
	tabelas, err := tabelasPreco(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make([]RelatorioColuna, len(tabelas))
	for i, t := range tabelas {
		out[i] = RelatorioColuna{ID: colunaPreco(t.id), Titulo: t.nome, Tipo: TipoDinheiro, Padrao: true}
	}
	return out, nil
}

type tabelaPreco struct {
	id   uuid.UUID
	nome string
}

func colunaPreco(id uuid.UUID) string { return "preco_" + strings.ReplaceAll(id.String(), "-", "") }

func tabelasPreco(ctx context.Context, tx pgx.Tx) ([]tabelaPreco, error) {
	rows, err := tx.Query(ctx, `SELECT id, nome FROM tabelas_preco WHERE ativo ORDER BY padrao DESC, nome`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tabelaPreco
	for rows.Next() {
		var t tabelaPreco
		if err := rows.Scan(&t.id, &t.nome); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// itensBase monta o filtro de produtos da lista (itens.ListaSQL) a partir dos filtros do relatório, já conferidos sob RLS.
func itensBase(ctx context.Context, tx pgx.Tx, c Consulta) (string, []any, error) {
	f := itens.Filtro{Q: c.F["nome"], SituacaoEstoque: c.F["situacao_estoque"]}
	switch c.F["ativo"] {
	case "sim":
		f.Ativo = "true"
	case "nao":
		f.Ativo = "false"
	}
	if id := c.F["loja_id"]; id != "" && id != "todas" {
		f.LojaID = id
	}
	for _, id := range []string{"grupo_id", "fornecedor_id", "tag_id"} {
		if v := c.F[id]; v != "" {
			if err := confereTexto(ctx, tx, v, id); err != nil {
				return "", nil, err
			}
		}
	}
	f.GrupoID, f.FornecedorID, f.TagID = c.F["grupo_id"], c.F["fornecedor_id"], c.F["tag_id"]
	if c.LojasFiltrar {
		f.Lojas = c.Lojas
		if f.Lojas == nil {
			f.Lojas = []uuid.UUID{} // sem lojas permitidas não é «todas»
		}
		// uma loja só (a loja ativa, quando o filtro vem vazio): mesma restrição do loja_id explícito
		if f.LojaID == "" && len(f.Lojas) == 1 {
			f.LojaID = f.Lojas[0].String()
		}
	}
	from, args := itens.ListaSQL(itens.Produto, f)
	if v := strings.TrimSpace(c.F["codigo"]); v != "" {
		ca := db.NovasCondicoes().ComArgs(args...)
		p := ca.Param(db.Contem(v))
		from += " AND (i.codigo ILIKE " + p + " OR coalesce(i.codigo_barras,'') ILIKE " + p + ")"
		args = ca.Args
	}
	return from, args, nil
}

// custoLoja é o custo vigente de um saldo (il = item_lojas, x = o item do saldo): o da loja ou, sem ele, o do cadastro (OE-21).
const custoLoja = `coalesce(il.custo_medio,x.custo+x.despesas_acessorias+x.outras_despesas)`

func rodarPosicao(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	// EST-05: «Posição em» numa data passada reconstrói saldo e custo do razão de movimentos; vazio ou hoje segue o saldo atual, como sempre.
	if fim, passada, err := fimDoDiaPassado(c.F["posicao_em"]); err != nil {
		return out, err
	} else if passada {
		return rodarPosicaoEm(ctx, tx, c, fim)
	}
	from, args, err := itensBase(ctx, tx, c)
	if err != nil {
		return out, err
	}
	base := ` WITH b AS (SELECT i.id, e.atual, e.minimo, e.maximo, e.reservado` + from + `) `
	// OE-21: o custo de cada saldo é o da loja a que ele pertence (o próprio da loja ou, sem ele, o do cadastro); `cu` é o custo unitário
	// (médio ponderado pelo saldo positivo das lojas do filtro; sem saldo, a média simples dos custos das lojas)
	custoLateral := ` LEFT JOIN LATERAL (SELECT coalesce(sum(il.atual*` + custoLoja + `),0) custo,
 coalesce(sum(greatest(il.atual,0)*` + custoLoja + `)/nullif(sum(greatest(il.atual,0)),0),avg(` + custoLoja + `)) cu` + saldoDosItens + `) ct ON true`

	var n int
	var qtd, custo decimal.Decimal
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int, coalesce(sum(b.atual),0), coalesce(sum(ct.custo),0) FROM b JOIN itens i ON i.id=b.id`+custoLateral, args...).Scan(&n, &qtd, &custo); err != nil {
		return out, err
	}
	out.Total = n
	if c.Exportar && n > c.Limite {
		return out, nil
	}
	tabelas, err := tabelasPreco(ctx, tx)
	if err != nil {
		return out, err
	}
	// valor de venda total por tabela: saldo de cada item (ou variação) × o preço dele na tabela
	vendas := map[uuid.UUID]decimal.Decimal{}
	rows, err := tx.Query(ctx, base+`SELECT p.tabela_id, coalesce(sum(il.atual*p.valor),0) FROM b JOIN itens i ON i.id=b.id
 JOIN itens x ON ((x.id=i.id AND NOT i.possui_variacoes) OR x.pai_id=i.id) AND x.deleted_at IS NULL
 JOIN item_lojas il ON il.item_id=x.id AND ($2::uuid IS NULL OR il.loja_id=$2::uuid) AND ($3::uuid[] IS NULL OR il.loja_id=ANY($3))
 JOIN item_precos p ON p.item_id=x.id GROUP BY p.tabela_id`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var v decimal.Decimal
		if err := rows.Scan(&id, &v); err != nil {
			return out, err
		}
		vendas[id] = v
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Quantidade", Valor: qtd.String(), Tipo: "numero", Detalhe: "unidades em estoque"},
		{Rotulo: "Custo total", Valor: custo.StringFixed(2), Tipo: "dinheiro", Detalhe: "investido em estoque", Custo: true},
	}
	for _, t := range tabelas {
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Total " + t.nome, Valor: vendas[t.id].StringFixed(2), Tipo: "dinheiro", Detalhe: "valor de venda total"})
	}
	// uma coluna de preço por tabela escolhida; o id da coluna vem do catálogo, mas é conferido como uuid antes de entrar no SQL
	var precos strings.Builder
	for _, col := range c.Colunas {
		if !strings.HasPrefix(col.ID, "preco_") {
			continue
		}
		hex := strings.TrimPrefix(col.ID, "preco_")
		id, err := uuid.Parse(hex)
		if err != nil {
			return out, apperr.Invalid(map[string]string{"colunas": "Coluna desconhecida: " + col.ID + "."})
		}
		fmt.Fprintf(&precos, `,(SELECT app_casas(p.valor,2) FROM item_precos p WHERE p.item_id=i.id AND p.tabela_id='%s') "%s"`, id, col.ID)
	}
	dir := c.Direcao()
	sql := base + `, v AS (SELECT i.id,i.codigo,i.nome,coalesce(i.codigo_barras,'') barras,coalesce(u.sigla,'') unidade,
 trim_scale(b.atual) estoque,trim_scale(b.reservado) reservado,trim_scale(b.atual-b.reservado) disponivel,trim_scale(b.minimo) minimo,trim_scale(b.maximo) maximo,trim_scale(b.atual-b.minimo) diferenca,
 round(ct.custo,2) custo_total,round(CASE WHEN i.possui_variacoes THEN ct.custo/nullif(b.atual,0) ELSE coalesce(ct.cu,i.custo+i.despesas_acessorias+i.outras_despesas) END,2) custo_unit,
 app_localizacao_estoque(i.id) localizacao` + precos.String() + `
 FROM b JOIN itens i ON i.id=b.id LEFT JOIN unidades u ON u.id=i.unidade_id` + custoLateral + `)
 SELECT row_to_json(v) FROM v ORDER BY ` + fmt.Sprintf("%s %s NULLS LAST,codigo,id%s", c.OrdemSQL, dir, c.SQLJanela())
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, sql, args)
	return out, err
}

func rodarMovimentacoes(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	from, args, err := itensBase(ctx, tx, c)
	if err != nil {
		return out, err
	}
	var de, ate any
	if c.F["de"] != "" {
		de = c.F["de"]
	}
	if c.F["ate"] != "" {
		ate = c.F["ate"]
	}
	ca := db.NovasCondicoes().ComArgs(args...)
	pd, pa := ca.Param(de)+"::date", ca.Param(ate)+"::date"
	args = ca.Args
	periodo := `(` + pd + ` IS NULL OR m.dia>=` + pd + `) AND (` + pa + ` IS NULL OR m.dia<=` + pa + `)`
	base := ` WITH b AS (SELECT i.id` + from + `),
 m AS (SELECT b.id item,mv.tipo,mv.quantidade q,mv.custo_unit,(mv.created_at AT TIME ZONE 'America/Sao_Paulo')::date dia
 FROM b JOIN itens x ON (x.id=b.id OR x.pai_id=b.id) AND x.deleted_at IS NULL
 JOIN estoque_movimentos mv ON mv.item_id=x.id AND ($2::uuid IS NULL OR mv.loja_id=$2::uuid) AND ($3::uuid[] IS NULL OR mv.loja_id=ANY($3))),
 v AS (SELECT m.item id,
 coalesce(sum(CASE WHEN m.tipo='entrada' THEN m.q ELSE -m.q END) FILTER (WHERE ` + pd + ` IS NOT NULL AND m.dia<` + pd + `),0) anterior,
 coalesce(sum(m.q) FILTER (WHERE m.tipo='entrada' AND ` + periodo + `),0) entrada,
 coalesce(sum(m.q) FILTER (WHERE m.tipo='saida' AND ` + periodo + `),0) saida,
 sum(m.q*m.custo_unit) FILTER (WHERE m.tipo='entrada' AND m.custo_unit>0 AND ` + periodo + `)/nullif(sum(m.q) FILTER (WHERE m.tipo='entrada' AND m.custo_unit>0 AND ` + periodo + `),0) custo_ent
 FROM m GROUP BY m.item),
 r AS (SELECT i.id,i.codigo,i.nome,coalesce(nullif(i.codigo_barras,''),'SEM GTIN') barras,coalesce(i.ncm,'') ncm,
 trim_scale(v.anterior) anterior,trim_scale(v.entrada) entrada,trim_scale(v.saida) saida,trim_scale(v.anterior+v.entrada-v.saida) saldo,coalesce(u.sigla,'') unidade,
 round(coalesce(v.custo_ent,(SELECT il.custo_medio FROM item_lojas il WHERE il.item_id=i.id AND il.loja_id=$2::uuid),i.custo_medio,i.custo+i.despesas_acessorias+i.outras_despesas),2) custo_medio
 FROM v JOIN itens i ON i.id=v.id LEFT JOIN unidades u ON u.id=i.unidade_id WHERE v.anterior<>0 OR v.entrada<>0 OR v.saida<>0) `
	var n int
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int FROM r`, args...).Scan(&n); err != nil {
		return out, err
	}
	out.Total = n
	if c.Exportar && n > c.Limite {
		return out, nil
	}
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(r) FROM r ORDER BY %s %s NULLS LAST,codigo,id%s", c.OrdemSQL, c.Direcao(), c.SQLJanela()), args)
	return out, err
}

func rodarCotacoes(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b := &db.Condicoes{}
	b.Raw("c.deleted_at IS NULL")
	if c.LojasFiltrar {
		b.Add("c.loja_id = ANY(?::uuid[])", c.Lojas)
	}
	if v := c.F["de"]; v != "" {
		b.Add("c.data>=?::date", v)
	}
	if v := c.F["ate"]; v != "" {
		b.Add("c.data<=?::date", v)
	}
	if v := c.F["fornecedor_id"]; v != "" {
		if err := confereTexto(ctx, tx, v, "fornecedor_id"); err != nil {
			return out, err
		}
		b.Add("EXISTS (SELECT 1 FROM cotacao_fornecedores f WHERE f.cotacao_id=c.id AND f.fornecedor_id=?)", v)
	}
	if v := c.F["item_id"]; v != "" {
		if err := confereTexto(ctx, tx, v, "item_id"); err != nil {
			return out, err
		}
		b.Add("EXISTS (SELECT 1 FROM cotacao_itens x WHERE x.cotacao_id=c.id AND x.item_id=?)", v)
	}
	if v := c.F["numero"]; v != "" {
		num, err := strconv.ParseInt(v, 10, 64)
		if err != nil || num <= 0 {
			return out, apperr.Invalid(map[string]string{"numero": "Informe o número da cotação."})
		}
		b.Add("c.numero=?", num)
	}
	filtroSit := ""
	whereBase := strings.Join(b.Onde, " AND ")
	if c.F["situacao"] != "" {
		filtroSit = " WHERE sit=" + b.Param(c.F["situacao"])
	}
	base := ` WITH v AS (SELECT c.id,c.numero,c.data d,c.data::text data,c.prazo::text prazo,l.nome loja,` + estoque.SituacaoCotacaoSQL + ` sit,
 coalesce((SELECT string_agg(p.nome,', ' ORDER BY p.nome) FROM cotacao_fornecedores f JOIN pessoas p ON p.id=f.fornecedor_id WHERE f.cotacao_id=c.id),'') fornecedores,
 (SELECT count(*) FROM cotacao_itens x WHERE x.cotacao_id=c.id) itens,
 (SELECT count(*) FROM cotacao_fornecedores f WHERE f.cotacao_id=c.id AND f.respondido_em IS NOT NULL) respondidos,
 (SELECT count(*) FROM cotacao_fornecedores f WHERE f.cotacao_id=c.id) consultados
 FROM cotacoes c JOIN lojas l ON l.id=c.loja_id WHERE ` + whereBase + `),
 w AS (SELECT v.*,respondidos||' de '||consultados respostas,CASE sit WHEN 'rascunho' THEN 'Rascunho' WHEN 'aguardando' THEN 'Aguardando resposta' WHEN 'respondida' THEN 'Respondida' ELSE 'Compra gerada' END situacao
 FROM v` + filtroSit + `) `
	var n, rasc, aguard, resp, comp int
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int,count(*) FILTER (WHERE sit='rascunho')::int,count(*) FILTER (WHERE sit='aguardando')::int,
 count(*) FILTER (WHERE sit='respondida')::int,count(*) FILTER (WHERE sit='compra_gerada')::int FROM w`, b.Args...).Scan(&n, &rasc, &aguard, &resp, &comp); err != nil {
		return out, err
	}
	out.Total = n
	if c.Exportar && n > c.Limite {
		return out, nil
	}
	out.Cartoes = []RelatorioCartao{
		{Rotulo: "Cotações", Valor: fmt.Sprint(n), Tipo: "numero", Detalhe: fmt.Sprintf("no período · %d em rascunho", rasc)},
		{Rotulo: "Aguardando resposta", Valor: fmt.Sprint(aguard), Tipo: "numero", Detalhe: "cotações enviadas"},
		{Rotulo: "Respondidas", Valor: fmt.Sprint(resp), Tipo: "numero", Detalhe: "todos os fornecedores responderam"},
		{Rotulo: "Compra gerada", Valor: fmt.Sprint(comp), Tipo: "numero", Detalhe: "viraram compra"},
	}
	dir := c.Direcao()
	var err error
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf(`SELECT row_to_json(w) FROM w ORDER BY %s %s NULLS LAST,numero %s,id%s`, c.OrdemSQL, dir, dir, c.SQLJanela()), b.Args)
	return out, err
}
