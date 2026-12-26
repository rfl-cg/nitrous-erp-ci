package iaresumo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Tipos de conteúdo do resumo. Cada um só aparece para quem tem a permissão da tela de onde o número vem.
const (
	TipoReceber     = "receber"
	TipoPagar       = "pagar"
	TipoEstoque     = "estoque"
	TipoNotas       = "notas"
	TipoCertificado = "certificado"
	TipoVendas      = "vendas"
	TipoInativos    = "inativos"
)

// IAResumoTipo descreve um tipo para a tela de configuração.
type IAResumoTipo struct {
	Chave     string `json:"chave"`
	Nome      string `json:"nome"`
	Permissao string `json:"permissao" doc:"Quem tem esta permissão (uma das alternativas separadas por «|») vê o tipo no resumo"`
}

var catalogo = []IAResumoTipo{
	{TipoReceber, "Contas a receber: atrasadas, de hoje e de amanhã", "financeiro.receber.ver"},
	{TipoPagar, "Contas a pagar: atrasadas, de hoje e de amanhã", "financeiro.pagar.ver"},
	{TipoEstoque, "Estoque abaixo do mínimo", "itens.produtos.ver|estoque.movimentacoes.ver"},
	{TipoNotas, "Notas fiscais rejeitadas ou em contingência", "fiscal.notas.ver"},
	{TipoCertificado, "Certificado digital vencendo", "fiscal.certificado.ver"},
	{TipoVendas, "Vendas de ontem fora do padrão", "vendas.vendas.ver"},
	{TipoInativos, "Clientes sem comprar há 90 dias", "relatorios.cadastros.ver"},
}

func tipoInfo(chave string) (IAResumoTipo, bool) {
	for _, t := range catalogo {
		if t.Chave == chave {
			return t, true
		}
	}
	return IAResumoTipo{}, false
}

// IAResumoItem é uma linha do resumo. Os números saem de consultas do sistema; Texto é a frase (da IA, depois de validada, ou a fixa).
type IAResumoItem struct {
	Tipo      string            `json:"tipo"`
	Titulo    string            `json:"titulo"`
	Valor     string            `json:"valor" doc:"Número principal, já formatado (R$ 1.234,56 ou «7 clientes»)"`
	Texto     string            `json:"texto" doc:"Frase curta sobre o item"`
	Destaque  string            `json:"destaque,omitempty" doc:"Detalhe vindo do sistema (pode citar um nome de cadastro)"`
	Gravidade string            `json:"gravidade" enum:"alta,media,info"`
	Pergunta  string            `json:"pergunta" doc:"Pergunta pronta para «Perguntar sobre isto»"`
	Rota      string            `json:"rota" doc:"Tela do assunto, dentro do app"`
	Fatos     map[string]string `json:"-"` // o que a IA recebe: só números e rótulos fixos, nunca nomes de cadastros
	fixo      string            // a frase fixa (usada quando a IA não responde ou foi reprovada)
}

func brl(s string) string { return "R$ " + br.Moeda(s) }

// limpa tira controles e quebras e corta: nomes de cadastros viram texto seguro para a tela e para o e-mail.
func limpa(s string, max int) string { return texto.Reticencias(texto.UmaLinha(s), max) }

// escopo é o recorte do que a pessoa pode ver: as lojas dela (S-04).
type escopo struct {
	lojas    []uuid.UUID
	restrito bool
}

// param guarda as lojas da pessoa em c e devolve o `$n` delas, ou "" quando ela acessa todas (sem filtro, sem argumento). Chame uma vez
// por consulta (duas consultas com os mesmos argumentos usam o mesmo `$n`).
func (e escopo) param(c *db.Condicoes) string {
	if !e.restrito {
		return ""
	}
	return c.Param(e.lojas)
}

// filtro devolve « AND col = ANY($n)» quando a pessoa só acessa algumas lojas; p vem de escopo.param.
func (e escopo) filtro(col, p string) string {
	if p == "" {
		return ""
	}
	return " AND " + col + " = ANY(" + p + "::uuid[])"
}

func pode(p authctx.Principal, perm string) bool {
	for _, alt := range strings.Split(perm, "|") {
		if p.Can(alt) {
			return true
		}
	}
	return false
}

// coletar monta os itens do dia para a pessoa do principal do contexto: só os tipos ligados e permitidos, só as lojas dela.
func coletar(ctx context.Context, tx pgx.Tx, ligados []string, dia string) ([]IAResumoItem, error) {
	p := authctx.Atual(ctx)
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return nil, err
	}
	e := escopo{lojas, restrito}
	var out []IAResumoItem
	for _, t := range catalogo {
		if !slices.Contains(ligados, t.Chave) || !pode(p, t.Permissao) {
			continue
		}
		var it *IAResumoItem
		var err error
		switch t.Chave {
		case TipoReceber, TipoPagar:
			it, err = itemContas(ctx, tx, e, t.Chave, dia)
		case TipoEstoque:
			it, err = itemEstoque(ctx, tx, e)
		case TipoNotas:
			it, err = itemNotas(ctx, tx, e, dia)
		case TipoCertificado:
			it, err = itemCertificado(ctx, tx, e, dia)
		case TipoVendas:
			it, err = itemVendas(ctx, tx, e, dia)
		case TipoInativos:
			it, err = itemInativos(ctx, tx, e, dia)
		}
		if err != nil {
			return nil, fmt.Errorf("resumo %s: %w", t.Chave, err)
		}
		if it != nil {
			out = append(out, *it)
		}
	}
	return out, nil
}

func itemContas(ctx context.Context, tx pgx.Tx, e escopo, tipo, dia string) (*IAResumoItem, error) {
	const base = `SELECT count(*) FILTER (WHERE vencimento < $1::date)::int, coalesce(sum(s) FILTER (WHERE vencimento < $1::date), 0)::text,
		count(*) FILTER (WHERE vencimento = $1::date)::int, coalesce(sum(s) FILTER (WHERE vencimento = $1::date), 0)::text,
		count(*) FILTER (WHERE vencimento = $1::date + 1)::int, coalesce(sum(s) FILTER (WHERE vencimento = $1::date + 1), 0)::text
		FROM (SELECT vencimento, valor + juros - desconto - valor_pago AS s FROM lancamentos
		WHERE tipo = $2 AND deleted_at IS NULL AND cancelado_em IS NULL AND valor_pago < valor + juros - desconto AND vencimento <= $1::date + 1`
	c := db.NovasCondicoes().ComArgs(dia, tipo)
	pl := e.param(c)
	q := base + e.filtro("loja_id", pl) + `) x`
	var nA, nH, nM int
	var vA, vH, vM string
	if err := tx.QueryRow(ctx, q, c.Args...).Scan(&nA, &vA, &nH, &vH, &nM, &vM); err != nil {
		return nil, err
	}
	if nA+nH+nM == 0 {
		return nil, nil
	}
	total := num.DecOuZero(vA).Add(num.DecOuZero(vH)).Add(num.DecOuZero(vM)).StringFixed(2)
	rotulo := map[string]string{TipoReceber: "a receber", TipoPagar: "a pagar"}[tipo]
	it := &IAResumoItem{Tipo: tipo, Titulo: "Contas " + rotulo, Valor: brl(total),
		Fatos: map[string]string{"atrasadas": fmt.Sprint(nA), "atrasadas_valor": brl(vA), "hoje": fmt.Sprint(nH), "hoje_valor": brl(vH), "amanha": fmt.Sprint(nM), "amanha_valor": brl(vM)}}
	var partes []string
	if nA > 0 {
		partes = append(partes, fmt.Sprintf("%s em atraso (%s)", texto.Plural(nA, "conta", "contas"), brl(vA)))
	}
	if nH > 0 {
		partes = append(partes, fmt.Sprintf("%d vencem hoje (%s)", nH, brl(vH)))
	}
	if nM > 0 {
		partes = append(partes, fmt.Sprintf("%d vencem amanhã (%s)", nM, brl(vM)))
	}
	it.fixo = strings.Join(partes, "; ") + "."
	it.Texto = it.fixo
	switch {
	case nA > 0 && tipo == TipoReceber, nA > 0 && tipo == TipoPagar:
		it.Gravidade = "alta"
	case nH > 0:
		it.Gravidade = "media"
	default:
		it.Gravidade = "info"
	}
	if tipo == TipoReceber {
		it.Pergunta, it.Rota = "Quais clientes estão com contas atrasadas e há quanto tempo?", "/financeiro/contas-a-receber"
		it.Destaque = maiorConta(ctx, tx, e, tipo, dia, "Maior atraso")
	} else {
		it.Pergunta, it.Rota = "Quais contas a pagar vencem hoje e amanhã, e as que estão atrasadas?", "/financeiro/contas-a-pagar"
		it.Destaque = maiorConta(ctx, tx, e, tipo, dia, "Maior conta")
	}
	return it, nil
}

// maiorConta cita a maior conta atrasada (ou, sem atraso, a maior de hoje). Vem do sistema e nunca vai à IA.
func maiorConta(ctx context.Context, tx pgx.Tx, e escopo, tipo, dia, rotulo string) string {
	c := db.NovasCondicoes().ComArgs(dia, tipo)
	pl := e.param(c)
	q := `SELECT coalesce(nullif(l.descricao, ''), 'sem descrição'), coalesce(p.nome, ''), (l.valor + l.juros - l.desconto - l.valor_pago)::text, l.vencimento::text
		FROM lancamentos l LEFT JOIN pessoas p ON p.id = l.pessoa_id
		WHERE l.tipo = $2 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.valor_pago < l.valor + l.juros - l.desconto AND l.vencimento <= $1::date` + e.filtro("l.loja_id", pl) +
		` ORDER BY (l.vencimento < $1::date) DESC, (l.valor + l.juros - l.desconto - l.valor_pago) DESC, l.id LIMIT 1`
	var desc, pessoa, saldo, venc string
	if err := tx.QueryRow(ctx, q, c.Args...).Scan(&desc, &pessoa, &saldo, &venc); err != nil {
		return ""
	}
	nome := desc
	if pessoa != "" {
		nome = pessoa
	}
	d, _ := br.DataISO(venc)
	return fmt.Sprintf("%s: %s, %s, vence em %s", rotulo, limpa(nome, 60), brl(saldo), br.DataBRDe(d))
}

func itemEstoque(ctx context.Context, tx pgx.Tx, e escopo) (*IAResumoItem, error) {
	c := db.NovasCondicoes()
	pl := e.param(c)
	q := `SELECT count(DISTINCT i.item_id)::int, count(DISTINCT i.item_id) FILTER (WHERE i.atual <= 0)::int
		FROM item_lojas i JOIN itens p ON p.id = i.item_id JOIN lojas l ON l.id = i.loja_id
		WHERE l.ativo AND p.deleted_at IS NULL AND p.ativo AND p.movimenta_estoque AND i.minimo > 0 AND i.atual < i.minimo` + e.filtro("i.loja_id", pl)
	var n, zerados int
	if err := tx.QueryRow(ctx, q, c.Args...).Scan(&n, &zerados); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	it := &IAResumoItem{Tipo: TipoEstoque, Titulo: "Estoque abaixo do mínimo", Valor: texto.Plural(n, "produto", "produtos"), Gravidade: "media",
		Fatos:    map[string]string{"produtos": fmt.Sprint(n), "zerados": fmt.Sprint(zerados)},
		Pergunta: "Quais produtos estão abaixo do mínimo e o que devo comprar?", Rota: "/estoque/movimentacoes"}
	it.fixo = texto.Plural(n, "produto está", "produtos estão") + " abaixo do mínimo"
	if zerados > 0 {
		it.Gravidade = "alta"
		it.fixo += fmt.Sprintf("; %d já zerado%s", zerados, map[bool]string{true: "", false: "s"}[zerados == 1])
	}
	it.fixo += "."
	it.Texto = it.fixo
	q2 := `SELECT p.nome, i.atual::float8::text, i.minimo::float8::text FROM item_lojas i JOIN itens p ON p.id = i.item_id JOIN lojas l ON l.id = i.loja_id
		WHERE l.ativo AND p.deleted_at IS NULL AND p.ativo AND p.movimenta_estoque AND i.minimo > 0 AND i.atual < i.minimo` + e.filtro("i.loja_id", pl) + ` ORDER BY i.atual - i.minimo, p.nome LIMIT 1`
	var nome, atual, minimo string
	if err := tx.QueryRow(ctx, q2, c.Args...).Scan(&nome, &atual, &minimo); err == nil {
		it.Destaque = fmt.Sprintf("Mais crítico: %s (saldo %s, mínimo %s)", limpa(nome, 60), atual, minimo)
	}
	return it, nil
}

func itemNotas(ctx context.Context, tx pgx.Tx, e escopo, dia string) (*IAResumoItem, error) {
	c := db.NovasCondicoes().ComArgs(dia)
	pl := e.param(c)
	q := `SELECT count(*) FILTER (WHERE forma_emissao <> 9 AND status = 'rejeitada' AND emissao >= $1::date - 30)::int,
		count(*) FILTER (WHERE forma_emissao = 9 AND status IN ('rascunho','rejeitada'))::int
		FROM notas_fiscais WHERE deleted_at IS NULL` + e.filtro("loja_id", pl)
	var rej, cont int
	if err := tx.QueryRow(ctx, q, c.Args...).Scan(&rej, &cont); err != nil {
		return nil, err
	}
	if rej+cont == 0 {
		return nil, nil
	}
	it := &IAResumoItem{Tipo: TipoNotas, Titulo: "Notas com problema", Valor: texto.Plural(rej+cont, "nota", "notas"), Gravidade: "alta",
		Fatos:    map[string]string{"rejeitadas": fmt.Sprint(rej), "contingencia": fmt.Sprint(cont)},
		Pergunta: "O que aconteceu com as notas rejeitadas ou em contingência?", Rota: "/fiscal/nfe"}
	var partes []string
	if rej > 0 {
		partes = append(partes, texto.Plural(rej, "nota rejeitada", "notas rejeitadas")+" nos últimos 30 dias")
	}
	if cont > 0 {
		partes = append(partes, texto.Plural(cont, "nota em contingência esperando transmissão", "notas em contingência esperando transmissão"))
	}
	it.fixo = strings.Join(partes, "; ") + "."
	it.Texto = it.fixo
	q2 := `SELECT modelo, numero, coalesce(motivo, '') FROM notas_fiscais WHERE deleted_at IS NULL AND status = 'rejeitada' AND forma_emissao <> 9 AND emissao >= $1::date - 30` + e.filtro("loja_id", pl) + ` ORDER BY emissao DESC LIMIT 1`
	var modelo, numero int64
	var motivo string
	if err := tx.QueryRow(ctx, q2, c.Args...).Scan(&modelo, &numero, &motivo); err == nil {
		it.Destaque = fmt.Sprintf("Última rejeitada: %s nº %d. %s", map[int64]string{55: "NF-e", 65: "NFC-e"}[modelo], numero, limpa(motivo, 100))
	}
	return it, nil
}

func itemCertificado(ctx context.Context, tx pgx.Tx, e escopo, dia string) (*IAResumoItem, error) {
	c := db.NovasCondicoes().ComArgs(dia)
	pl := e.param(c)
	q := `SELECT l.nome, c.valido_ate::date::text, (c.valido_ate::date - $1::date)::int FROM fiscal_certificados c JOIN lojas l ON l.id = c.loja_id
		WHERE l.ativo AND c.valido_ate::date BETWEEN $1::date - 30 AND $1::date + 30` + e.filtro("c.loja_id", pl) + ` ORDER BY c.valido_ate`
	rows, err := tx.Query(ctx, q, c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var n, vencidos, menor int
	var primeira string
	menor = 1 << 30
	for rows.Next() {
		var loja, ate string
		var dias int
		if err := rows.Scan(&loja, &ate, &dias); err != nil {
			return nil, err
		}
		if n == 0 {
			d, _ := br.DataISO(ate)
			primeira = fmt.Sprintf("%s: vence em %s", limpa(loja, 60), br.DataBRDe(d))
			if dias < 0 {
				primeira = fmt.Sprintf("%s: venceu em %s", limpa(loja, 60), br.DataBRDe(d))
			}
		}
		n++
		if dias < 0 {
			vencidos++
		}
		menor = min(menor, dias)
	}
	if err := rows.Err(); err != nil || n == 0 {
		return nil, err
	}
	it := &IAResumoItem{Tipo: TipoCertificado, Titulo: "Certificado digital", Valor: texto.Plural(n, "certificado", "certificados"), Gravidade: "media", Destaque: primeira,
		Fatos:    map[string]string{"certificados": fmt.Sprint(n), "vencidos": fmt.Sprint(vencidos), "menor_prazo_dias": fmt.Sprint(max(menor, 0))},
		Pergunta: "Como renovo o certificado digital que está vencendo?", Rota: "/fiscal/auxiliares?aba=certificado"}
	if menor <= 7 {
		it.Gravidade = "alta"
	}
	if vencidos > 0 {
		it.fixo = texto.Plural(vencidos, "certificado já venceu", "certificados já venceram") + "; sem ele não há emissão de notas."
	} else {
		it.fixo = texto.Plural(n, "certificado vence", "certificados vencem") + fmt.Sprintf(" em até %d dias.", menor)
	}
	it.Texto = it.fixo
	return it, nil
}

func itemVendas(ctx context.Context, tx pgx.Tx, e escopo, dia string) (*IAResumoItem, error) {
	c := db.NovasCondicoes().ComArgs(dia)
	pl := e.param(c)
	q := `SELECT coalesce(sum(p.total) FILTER (WHERE p.data_venda = $1::date - 1), 0)::text,
		coalesce(sum(p.total) FILTER (WHERE p.data_venda BETWEEN $1::date - 31 AND $1::date - 2), 0)::text
		FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id
		WHERE p.deleted_at IS NULL AND p.etapa = 'venda' AND s.lanca_financeiro AND p.data_venda BETWEEN $1::date - 31 AND $1::date - 1` + e.filtro("p.loja_id", pl)
	var ontemS, janelaS string
	if err := tx.QueryRow(ctx, q, c.Args...).Scan(&ontemS, &janelaS); err != nil {
		return nil, err
	}
	ontem := num.DecOuZero(ontemS)
	media := num.DecOuZero(janelaS).Div(decimal.NewFromInt(30)).Round(2)
	if !media.IsPositive() {
		return nil, nil // sem histórico não há padrão para comparar
	}
	pct := ontem.Sub(media).Div(media).Mul(decimal.NewFromInt(100)).Round(0).IntPart()
	if pct > -20 && pct < 20 {
		return nil, nil // dentro do padrão não vira aviso
	}
	sentido, grav := "acima", "info"
	abs := pct
	if pct < 0 {
		sentido, grav, abs = "abaixo", "media", -pct
	}
	sinal := "+"
	if pct < 0 {
		sinal = "-"
	}
	it := &IAResumoItem{Tipo: TipoVendas, Titulo: "Vendas de ontem", Valor: brl(ontem.StringFixed(2)), Gravidade: grav,
		Fatos:    map[string]string{"ontem": brl(ontem.StringFixed(2)), "media_30_dias": brl(media.StringFixed(2)), "diferenca_percentual": fmt.Sprintf("%s%d%%", sinal, abs), "sentido": sentido},
		Pergunta: "Por que as vendas de ontem ficaram " + sentido + " da média?", Rota: "/relatorios/vendas/vendas"}
	it.fixo = fmt.Sprintf("%d%% %s da média diária dos últimos 30 dias (%s).", abs, sentido, brl(media.StringFixed(2)))
	it.Texto = it.fixo
	return it, nil
}

func itemInativos(ctx context.Context, tx pgx.Tx, e escopo, dia string) (*IAResumoItem, error) {
	c := db.NovasCondicoes().ComArgs(dia)
	pl := e.param(c)
	q := `SELECT count(*)::int FROM (SELECT p.cliente_id, max(p.data_venda) u FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id
		WHERE p.deleted_at IS NULL AND p.etapa = 'venda' AND s.lanca_financeiro AND p.cliente_id IS NOT NULL` + e.filtro("p.loja_id", pl) + ` GROUP BY 1) x
		WHERE u < $1::date - 90 AND u >= $1::date - 730`
	var n int
	if err := tx.QueryRow(ctx, q, c.Args...).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	it := &IAResumoItem{Tipo: TipoInativos, Titulo: "Clientes sem comprar", Valor: texto.Plural(n, "cliente", "clientes"), Gravidade: "info",
		Fatos:    map[string]string{"clientes": fmt.Sprint(n), "dias_sem_comprar": "90"},
		Pergunta: "Quais clientes pararam de comprar e como posso reconquistá-los?", Rota: "/relatorios/cadastros/clientes-inativos"}
	it.fixo = texto.Plural(n, "cliente já comprou e não volta", "clientes já compraram e não voltam") + " há mais de 90 dias."
	it.Texto = it.fixo
	return it, nil
}
