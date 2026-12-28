package estoque

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// FOR-02: ficha de desempenho do fornecedor. Só leitura, sem tabela nova: tudo sai de dados que já existem.
//   - prazo: o prometido (prazo de entrega da cotação que virou a compra; senão, o prazo do produto no cadastro do fornecedor)
//     contra o recebimento (a data em que a última linha chegou: recebimentos parciais ou a entrada pela situação);
//   - entrega: quanto do pedido chegou, mais as divergências da conferência cega (recebido × esperado e avaria);
//   - preço: a variação do custo unitário entre a primeira e a última compra de cada item no período (só com relatorios.custos.ver);
//   - devolução: o valor devolvido ao fornecedor sobre o valor comprado.
//
// A nota (0 a 10) é a média ponderada dessas quatro notas pelos pesos fixos abaixo. Critério sem dado sai da conta e os pesos dos
// demais são reescalados; sem nenhuma compra avaliável o fornecedor fica «sem dados» (nunca nota zero).

const permDesempenhoFornecedor = "estoque.compras.ver"

// Pesos fixos da nota (soma 100). Aparecem na tela.
const (
	pesoPrazo     = 40
	pesoEntrega   = 30
	pesoPreco     = 20
	pesoDevolucao = 10

	pioraPrecoZero = 20.0 // alta de custo (%) que zera a nota de preço
	devolucaoZero  = 10.0 // devolução (% do comprado) que zera a nota de devolução
	maxListaPiores = 10
	maxDivergentes = 10
)

// DesempenhoPeso é um critério da nota, com o peso fixo e a nota que ele rendeu (nula quando não há dado).
type DesempenhoPeso struct {
	Criterio string   `json:"criterio" enum:"prazo,entrega,preco,devolucao"`
	Rotulo   string   `json:"rotulo"`
	Peso     int      `json:"peso" doc:"Peso fixo em % (a soma dos quatro é 100)"`
	Nota     *float64 `json:"nota,omitempty" required:"false" doc:"0 a 10; ausente quando o critério não tem dado (ou o preço está oculto): o peso dele é redistribuído"`
}

type DesempenhoPrazo struct {
	Avaliadas          int      `json:"avaliadas" doc:"Compras com prazo prometido já recebidas integralmente ou vencidas"`
	NoPrazo            int      `json:"no_prazo"`
	Atrasadas          int      `json:"atrasadas" doc:"Recebidas depois do prometido, ou ainda pendentes com o prazo vencido"`
	SemPrazo           int      `json:"sem_prazo" doc:"Compras sem prazo prometido (fora da conta do prazo)"`
	PctNoPrazo         *float64 `json:"pct_no_prazo,omitempty" required:"false"`
	PrometidoMedioDias *float64 `json:"prometido_medio_dias,omitempty" required:"false" doc:"Dias entre a emissão da compra e o prazo prometido, média das compras recebidas"`
	RecebidoMedioDias  *float64 `json:"recebido_medio_dias,omitempty" required:"false" doc:"Dias entre a emissão e o recebimento, média das mesmas compras"`
}

type DesempenhoDivergente struct {
	ItemID   string `json:"item_id"`
	Codigo   string `json:"codigo"`
	Nome     string `json:"nome"`
	Esperado string `json:"esperado" doc:"Quantidade esperada na conferência cega"`
	Recebido string `json:"recebido"`
	Avaria   string `json:"avaria,omitempty" required:"false"`
	Vezes    int    `json:"vezes" doc:"Quantas conferências deste produto divergiram"`
}

type DesempenhoEntrega struct {
	Avaliadas    int                    `json:"avaliadas" doc:"Compras já recebidas por inteiro ou com o prazo vencido"`
	Completas    int                    `json:"completas"`
	Pedido       string                 `json:"pedido" doc:"Soma das quantidades pedidas nas compras avaliadas (unidade da compra)"`
	Recebido     string                 `json:"recebido"`
	PctRecebido  *float64               `json:"pct_recebido,omitempty" required:"false"`
	LinhasAMenos int                    `json:"linhas_a_menos" doc:"Linhas de compra avaliadas recebidas em quantidade inferior ao pedido"`
	Conferencias int                    `json:"conferencias" doc:"Linhas conferidas às cegas no período"`
	DivergAMenos int                    `json:"diverg_a_menos" doc:"Conferência cega: recebido menos do que o esperado"`
	DivergAMais  int                    `json:"diverg_a_mais" doc:"Conferência cega: recebido mais do que o esperado"`
	Avarias      int                    `json:"avarias"`
	Divergentes  []DesempenhoDivergente `json:"divergentes" doc:"Produtos que mais divergiram (até 10)"`
}

type DesempenhoPiora struct {
	ItemID      string  `json:"item_id"`
	Codigo      string  `json:"codigo"`
	Nome        string  `json:"nome"`
	Compras     int     `json:"compras" doc:"Compras do item no período"`
	Primeiro    string  `json:"primeiro" doc:"Custo unitário da primeira compra do período"`
	Ultimo      string  `json:"ultimo" doc:"Custo unitário da última compra do período"`
	VariacaoPct float64 `json:"variacao_pct" doc:"Positivo: o custo subiu"`
}

type DesempenhoPreco struct {
	ItensAnalisados int               `json:"itens_analisados" doc:"Produtos comprados duas vezes ou mais no período"`
	VariacaoPct     *float64          `json:"variacao_pct,omitempty" required:"false" doc:"Variação média do custo, ponderada pelo valor comprado de cada produto"`
	Piores          []DesempenhoPiora `json:"piores" doc:"Os 10 produtos com maior alta de custo"`
}

type DesempenhoDevolucao struct {
	Comprado  string   `json:"comprado" sensivel:"custo" doc:"Valor das compras do período; vazio com o custo oculto"`
	Devolvido string   `json:"devolvido" sensivel:"custo" doc:"Valor devolvido ao fornecedor dessas compras; vazio com o custo oculto"`
	Pct       *float64 `json:"pct,omitempty" required:"false"`
}

// DesempenhoFornecedor é a ficha de um fornecedor.
type DesempenhoFornecedor struct {
	FornecedorID string              `json:"fornecedor_id"`
	Nome         string              `json:"nome"`
	Meses        int                 `json:"meses" enum:"6,12"`
	De           string              `json:"de" doc:"Início do período (emissão da compra), AAAA-MM-DD"`
	Ate          string              `json:"ate"`
	Compras      int                 `json:"compras" doc:"Compras do período (canceladas e excluídas não entram)"`
	SemDados     bool                `json:"sem_dados" doc:"Sem compra avaliável: não há nota (não é zero)"`
	Nota         *float64            `json:"nota,omitempty" required:"false" doc:"0 a 10, uma casa; ausente quando sem_dados"`
	VisaoParcial bool                `json:"visao_parcial" doc:"Visão parcial: só as lojas que você acessa (e sem as compras escondidas pela conferência cega). Dados de outras lojas não são considerados"`
	PrecoOculto  bool                `json:"preco_oculto" doc:"Sem relatorios.custos.ver: o preço não é considerado na nota nem exibido"`
	Pesos        []DesempenhoPeso    `json:"pesos"`
	Prazo        DesempenhoPrazo     `json:"prazo"`
	Entrega      DesempenhoEntrega   `json:"entrega"`
	Preco        *DesempenhoPreco    `json:"preco,omitempty" required:"false"`
	Devolucao    DesempenhoDevolucao `json:"devolucao"`
}

// DesempenhoResumo é a linha do fornecedor na lista (coluna «Nota»).
type DesempenhoResumo struct {
	FornecedorID string   `json:"fornecedor_id"`
	Nome         string   `json:"nome"`
	Compras      int      `json:"compras"`
	SemDados     bool     `json:"sem_dados"`
	Nota         *float64 `json:"nota,omitempty" required:"false"`
}

type DesempenhoLista struct {
	VisaoParcial bool               `json:"visao_parcial" doc:"Só as lojas que você acessa entram na nota"`
	Meses        int                `json:"meses"`
	PrecoOculto  bool               `json:"preco_oculto"`
	Items        []DesempenhoResumo `json:"items"`
}

// FiltroDesempenhoLista acrescenta os fornecedores da página (a tela pede só os que está mostrando).
type FiltroDesempenhoLista struct {
	FiltroDesempenho
	FornecedorIDs []uuid.UUID `query:"fornecedor_id" maxItems:"1000" doc:"Só estes fornecedores (os da página); vazio: todos com compra no período"`
}

// FiltroDesempenho escolhe a janela (6 ou 12 meses; padrão 12).
type FiltroDesempenho struct {
	Meses int `query:"meses" enum:"6,12" default:"12" doc:"Janela em meses, contada pela emissão da compra"`
}

// meses devolve a janela; 0 (omitido) pede o padrão, 12. Outro valor é recusado aqui, como o enum da API HTTP: o MCP o trocava
// por 12 em silêncio (SEG-50).
func (f FiltroDesempenho) meses() (int, error) {
	switch f.Meses {
	case 0, 12:
		return 12, nil
	case 6:
		return 6, nil
	}
	return 0, apperr.Invalid(map[string]string{"meses": "Use 6 ou 12 meses."})
}

// ---------- cálculo ----------

// notaDeCriterios soma as notas pelos pesos e reescala quando falta algum critério. nil = nada a avaliar.
func notaDeCriterios(pesos []DesempenhoPeso) *float64 {
	var soma, usado float64
	for _, p := range pesos {
		if p.Nota == nil {
			continue
		}
		soma += *p.Nota * float64(p.Peso)
		usado += float64(p.Peso)
	}
	if usado == 0 {
		return nil
	}
	return arred1(soma / usado)
}

func arred1(v float64) *float64 {
	r := math.Round(v*10) / 10
	return &r
}

func limitar(v float64) float64 { return math.Max(0, math.Min(10, v)) }

func pct1(parte, todo float64) *float64 {
	if todo <= 0 {
		return nil
	}
	return arred1(parte / todo * 100)
}

func notaPreco(variacaoPct float64) float64 { return limitar(10 - variacaoPct/pioraPrecoZero*10) }

func notaDevolucao(pct float64) float64 { return limitar(10 - pct/devolucaoZero*10) }

// montarPesos devolve os quatro critérios com as notas calculadas. Preço oculto ou sem dado: sem nota.
func montarPesos(prazo, entrega, preco, devolucao *float64) []DesempenhoPeso {
	nota10 := func(pct *float64) *float64 {
		if pct == nil {
			return nil
		}
		return arred1(limitar(*pct / 10))
	}
	return []DesempenhoPeso{
		{Criterio: "prazo", Rotulo: "Prazo", Peso: pesoPrazo, Nota: nota10(prazo)},
		{Criterio: "entrega", Rotulo: "Entrega completa", Peso: pesoEntrega, Nota: nota10(entrega)},
		{Criterio: "preco", Rotulo: "Preço", Peso: pesoPreco, Nota: preco},
		{Criterio: "devolucao", Rotulo: "Devoluções", Peso: pesoDevolucao, Nota: devolucao},
	}
}

type compraDesempenho struct {
	id          uuid.UUID
	fornecedor  uuid.UUID
	emissao     time.Time
	total       decimal.Decimal
	prometido   *time.Time
	recebidoEm  *time.Time
	qtdPedida   decimal.Decimal
	qtdRecebida decimal.Decimal
	linhasMenos int
}

type divergenteAcum struct {
	DesempenhoDivergente
	esperado, recebido decimal.Decimal
}

// agregado é o que se acumula por fornecedor antes de virar a ficha.
type agregado struct {
	nome        string
	compras     int
	comprado    decimal.Decimal
	devolvido   decimal.Decimal
	prazo       DesempenhoPrazo
	entrega     DesempenhoEntrega
	diasProm    []float64
	diasReal    []float64
	pedido      decimal.Decimal
	recebido    decimal.Decimal
	avaliadas   int // compras avaliadas (prazo ou entrega)
	divergentes map[uuid.UUID]*divergenteAcum
	preco       *DesempenhoPreco
	precoPeso   float64 // soma dos gastos
	precoSoma   float64 // soma variação × gasto
}

func media(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return arred1(s / float64(len(v)))
}

// calcularDesempenho lê as compras do período (de um fornecedor ou de todos) e acumula os critérios.
func calcularDesempenho(ctx context.Context, tx pgx.Tx, fornecedores []uuid.UUID, de, ate time.Time, verPreco bool) (map[uuid.UUID]*agregado, bool, error) {
	hoje := br.DiaCivil(ate)
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return nil, false, err
	}
	cegas := ExcluirComprasCegasSQL(ctx, "financeiro.pagar.ver")
	// visão parcial: o cálculo respeita o escopo de quem olha (lojas permitidas e conferência cega), nunca vaza outras lojas
	parcial := restrito || cegas != ""
	if cegas != "" {
		cegas = " AND " + cegas
	}
	rows, err := tx.Query(ctx, `SELECT c.id, c.fornecedor_id, coalesce(p.nome, p.razao_social, ''), c.data_emissao, c.total,
			coalesce((SELECT cf.prazo_entrega FROM cotacao_fornecedores cf WHERE cf.compra_id = c.id AND cf.fornecedor_id = c.fornecedor_id AND cf.prazo_entrega IS NOT NULL LIMIT 1),
				(SELECT c.data_emissao + max(f.prazo_dias) FROM compra_itens x JOIN item_fornecedores f ON f.item_id = x.item_id AND f.fornecedor_id = c.fornecedor_id
					WHERE x.compra_id = c.id AND f.prazo_dias IS NOT NULL)),
			CASE WHEN c.estoque_lancado
				THEN (SELECT (max(m.created_at) AT TIME ZONE 'America/Sao_Paulo')::date FROM estoque_movimentos m WHERE m.origem = 'compra' AND m.origem_id = c.id)
				ELSE (SELECT (max(r.created_at) AT TIME ZONE 'America/Sao_Paulo')::date FROM compra_recebimentos r WHERE r.compra_id = c.id AND r.estornado_em IS NULL) END,
			coalesce(sum(x.quantidade) FILTER (WHERE x.tipo = 'produto'), 0),
			coalesce(sum(least(CASE WHEN c.estoque_lancado THEN x.quantidade ELSE x.qtd_recebida END, x.quantidade)) FILTER (WHERE x.tipo = 'produto'), 0),
			count(*) FILTER (WHERE x.tipo = 'produto' AND (CASE WHEN c.estoque_lancado THEN x.quantidade ELSE x.qtd_recebida END) < x.quantidade)
		FROM compras c JOIN pessoas p ON p.id = c.fornecedor_id JOIN situacoes_compra s ON s.id = c.situacao_id
		JOIN compra_itens x ON x.compra_id = c.id
		WHERE c.deleted_at IS NULL AND c.tipo = 'produto' AND s.exibir_listagem AND c.data_emissao >= $1 AND c.data_emissao <= $2
			AND ($3::uuid[] IS NULL OR c.fornecedor_id = ANY($3)) AND (NOT $4 OR c.loja_id = ANY($5))`+cegas+`
		GROUP BY c.id, p.id`, de, ate, fornecedores, restrito, lojas)
	if err != nil {
		return nil, false, err
	}
	var compras []compraDesempenho
	ag := map[uuid.UUID]*agregado{}
	for rows.Next() {
		var c compraDesempenho
		var nome string
		if err := rows.Scan(&c.id, &c.fornecedor, &nome, &c.emissao, &c.total, &c.prometido, &c.recebidoEm, &c.qtdPedida, &c.qtdRecebida, &c.linhasMenos); err != nil {
			rows.Close()
			return nil, false, err
		}
		compras = append(compras, c)
		a := ag[c.fornecedor]
		if a == nil {
			a = &agregado{nome: nome, divergentes: map[uuid.UUID]*divergenteAcum{}}
			a.entrega.Divergentes = []DesempenhoDivergente{}
			ag[c.fornecedor] = a
		}
		a.compras++
		a.comprado = a.comprado.Add(c.total)
		fechada := c.linhasMenos == 0 && c.qtdPedida.IsPositive()
		vencida := c.prometido != nil && br.DiaCivil(*c.prometido).Before(hoje)
		if c.prometido == nil {
			a.prazo.SemPrazo++
		}
		// fechada sem data de recebimento (dado incompleto) não entra no prazo: não vira atraso
		avaliaPrazo := c.prometido != nil && ((fechada && c.recebidoEm != nil) || (!fechada && vencida))
		if avaliaPrazo {
			a.prazo.Avaliadas++
			if fechada && !br.DiaCivil(*c.recebidoEm).After(br.DiaCivil(*c.prometido)) {
				a.prazo.NoPrazo++
			} else {
				a.prazo.Atrasadas++
			}
		}
		if fechada && c.recebidoEm != nil {
			if c.prometido != nil {
				a.diasProm = append(a.diasProm, br.DiaCivil(*c.prometido).Sub(br.DiaCivil(c.emissao)).Hours()/24)
				a.diasReal = append(a.diasReal, br.DiaCivil(*c.recebidoEm).Sub(br.DiaCivil(c.emissao)).Hours()/24)
			}
		}
		if fechada || vencida {
			a.avaliadas++
			a.entrega.Avaliadas++
			if fechada {
				a.entrega.Completas++
			}
			a.entrega.LinhasAMenos += c.linhasMenos
			a.pedido = a.pedido.Add(c.qtdPedida)
			a.recebido = a.recebido.Add(c.qtdRecebida)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(compras) == 0 {
		return ag, parcial, nil
	}
	ids := make([]uuid.UUID, len(compras))
	porCompra := map[uuid.UUID]uuid.UUID{}
	for i, c := range compras {
		ids[i] = c.id
		porCompra[c.id] = c.fornecedor
	}
	if err := somarDivergencias(ctx, tx, ids, ag); err != nil {
		return nil, false, err
	}
	if err := somarDevolucoes(ctx, tx, ids, porCompra, ag); err != nil {
		return nil, false, err
	}
	if verPreco {
		if err := somarPreco(ctx, tx, ids, ag); err != nil {
			return nil, false, err
		}
	}
	return ag, parcial, nil
}

// COM-03: quando a conferência em 3 vias entrar na `main`, as divergências passam a vir dela em vez daqui.
// somarDivergencias usa a conferência cega (recebido × esperado e avaria) das compras do período. As linhas sem conferência cega não entram.
func somarDivergencias(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, ag map[uuid.UUID]*agregado) error {
	rows, err := tx.Query(ctx, `SELECT c.fornecedor_id, ri.item_id, i.codigo, i.nome || coalesce(' · ' || i.variacao, ''), ri.qtd_esperada, ri.quantidade, coalesce(ri.avaria, '')
		FROM compra_recebimento_itens ri JOIN compra_recebimentos r ON r.id = ri.recebimento_id AND r.estornado_em IS NULL
		JOIN compras c ON c.id = r.compra_id JOIN itens i ON i.id = ri.item_id
		WHERE c.id = ANY($1) AND ri.qtd_esperada IS NOT NULL`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var forn, item uuid.UUID
		var codigo, nome, avaria string
		var esperado, recebido decimal.Decimal
		if err := rows.Scan(&forn, &item, &codigo, &nome, &esperado, &recebido, &avaria); err != nil {
			return err
		}
		a := ag[forn]
		if a == nil {
			continue
		}
		a.entrega.Conferencias++
		menos, mais := recebido.LessThan(esperado), recebido.GreaterThan(esperado)
		if !menos && !mais && avaria == "" {
			continue
		}
		if menos {
			a.entrega.DivergAMenos++
		}
		if mais {
			a.entrega.DivergAMais++
		}
		if avaria != "" {
			a.entrega.Avarias++
		}
		d := a.divergentes[item]
		if d == nil {
			d = &divergenteAcum{DesempenhoDivergente: DesempenhoDivergente{ItemID: item.String(), Codigo: codigo, Nome: nome}}
			a.divergentes[item] = d
		}
		d.Vezes++
		d.esperado, d.recebido = d.esperado.Add(esperado), d.recebido.Add(recebido)
		if avaria != "" && d.Avaria == "" {
			d.Avaria = avaria
		}
	}
	return rows.Err()
}

func somarDevolucoes(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, porCompra map[uuid.UUID]uuid.UUID, ag map[uuid.UUID]*agregado) error {
	rows, err := tx.Query(ctx, `SELECT compra_id, sum(valor) FROM devolucoes_compra WHERE compra_id = ANY($1) GROUP BY compra_id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var v decimal.Decimal
		if err := rows.Scan(&id, &v); err != nil {
			return err
		}
		if a := ag[porCompra[id]]; a != nil {
			a.devolvido = a.devolvido.Add(v)
		}
	}
	return rows.Err()
}

// somarPreco compara, por produto, o custo unitário da primeira e da última compra do período (precisa de duas ou mais).
// O custo é normalizado pelo fator da linha (unidade de estoque), para caixa e unidade não se misturarem.
// Não usa custo_historico: ele é o custo médio da loja e mistura fornecedores.
func somarPreco(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, ag map[uuid.UUID]*agregado) error {
	rows, err := tx.Query(ctx, `WITH l AS (
			SELECT c.fornecedor_id, x.item_id, x.custo_unit / greatest(coalesce(nullif(x.fator, 0), 1), 0.000001) AS custo_unit,
				row_number() OVER (PARTITION BY c.fornecedor_id, x.item_id ORDER BY c.data_emissao, c.numero, x.ordem) AS ini,
				row_number() OVER (PARTITION BY c.fornecedor_id, x.item_id ORDER BY c.data_emissao DESC, c.numero DESC, x.ordem DESC) AS fim,
				count(*) OVER (PARTITION BY c.fornecedor_id, x.item_id) AS n,
				sum(x.subtotal) OVER (PARTITION BY c.fornecedor_id, x.item_id) AS gasto
			FROM compra_itens x JOIN compras c ON c.id = x.compra_id WHERE c.id = ANY($1) AND x.tipo = 'produto')
		SELECT a.fornecedor_id, a.item_id, i.codigo, i.nome || coalesce(' · ' || i.variacao, ''), a.custo_unit, z.custo_unit, a.n, a.gasto
		FROM l a JOIN l z ON z.fornecedor_id = a.fornecedor_id AND z.item_id = a.item_id AND z.fim = 1 JOIN itens i ON i.id = a.item_id
		WHERE a.ini = 1 AND a.n >= 2 AND a.custo_unit > 0`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var forn, item uuid.UUID
		var codigo, nome string
		var primeiro, ultimo, gasto decimal.Decimal
		var n int
		if err := rows.Scan(&forn, &item, &codigo, &nome, &primeiro, &ultimo, &n, &gasto); err != nil {
			return err
		}
		a := ag[forn]
		if a == nil {
			continue
		}
		if a.preco == nil {
			a.preco = &DesempenhoPreco{Piores: []DesempenhoPiora{}}
		}
		variacao := ultimo.Sub(primeiro).Div(primeiro).Mul(decimal.NewFromInt(100)).InexactFloat64()
		a.preco.ItensAnalisados++
		g := math.Max(gasto.InexactFloat64(), 0.01)
		a.precoPeso += g
		a.precoSoma += variacao * g
		a.preco.Piores = append(a.preco.Piores, DesempenhoPiora{ItemID: item.String(), Codigo: codigo, Nome: nome, Compras: n,
			Primeiro: num.TextoComCasas(primeiro, 4), Ultimo: num.TextoComCasas(ultimo, 4), VariacaoPct: *arred1(variacao)})
	}
	return rows.Err()
}

// fichaDe transforma o acumulado em ficha (pesos, nota e listas ordenadas).
func (a *agregado) ficha(id uuid.UUID, meses int, de, ate time.Time, verPreco bool) DesempenhoFornecedor {
	f := DesempenhoFornecedor{FornecedorID: id.String(), Nome: a.nome, Meses: meses, De: de.Format("2006-01-02"), Ate: ate.Format("2006-01-02"),
		Compras: a.compras, PrecoOculto: !verPreco}
	a.prazo.PctNoPrazo = pct1(float64(a.prazo.NoPrazo), float64(a.prazo.Avaliadas))
	a.prazo.PrometidoMedioDias, a.prazo.RecebidoMedioDias = media(a.diasProm), media(a.diasReal)
	f.Prazo = a.prazo
	a.entrega.Pedido, a.entrega.Recebido = num.TextoComCasas(a.pedido, 3), num.TextoComCasas(a.recebido, 3)
	a.entrega.PctRecebido = pct1(a.recebido.InexactFloat64(), a.pedido.InexactFloat64())
	for _, d := range a.divergentes {
		d.Esperado, d.Recebido = num.TextoComCasas(d.esperado, 3), num.TextoComCasas(d.recebido, 3)
		a.entrega.Divergentes = append(a.entrega.Divergentes, d.DesempenhoDivergente)
	}
	sort.Slice(a.entrega.Divergentes, func(i, j int) bool {
		x, y := a.entrega.Divergentes[i], a.entrega.Divergentes[j]
		if x.Vezes != y.Vezes {
			return x.Vezes > y.Vezes
		}
		return br.CompararNome(x.Nome, y.Nome) < 0
	})
	if len(a.entrega.Divergentes) > maxDivergentes {
		//texto:ok fatia de DesempenhoDivergente (ROB-33b: não é texto)
		a.entrega.Divergentes = a.entrega.Divergentes[:maxDivergentes]
	}
	f.Entrega = a.entrega
	pctDev := pct1(a.devolvido.InexactFloat64(), a.comprado.InexactFloat64())
	f.Devolucao = DesempenhoDevolucao{Comprado: num.S2(a.comprado), Devolvido: num.S2(a.devolvido), Pct: pctDev}

	var nPreco, nDev *float64
	if verPreco {
		p := a.preco
		if p == nil {
			p = &DesempenhoPreco{Piores: []DesempenhoPiora{}}
		}
		if p.ItensAnalisados > 0 && a.precoPeso > 0 {
			v := a.precoSoma / a.precoPeso
			p.VariacaoPct = arred1(v)
			nPreco = arred1(notaPreco(v))
		}
		sort.Slice(p.Piores, func(i, j int) bool {
			if p.Piores[i].VariacaoPct != p.Piores[j].VariacaoPct {
				return p.Piores[i].VariacaoPct > p.Piores[j].VariacaoPct
			}
			return br.CompararNome(p.Piores[i].Nome, p.Piores[j].Nome) < 0
		})
		if len(p.Piores) > maxListaPiores {
			//texto:ok fatia de DesempenhoPiora (ROB-33b: não é texto)
			p.Piores = p.Piores[:maxListaPiores]
		}
		f.Preco = p
	}
	if pctDev != nil && a.avaliadas > 0 {
		nDev = arred1(notaDevolucao(*pctDev))
	}
	f.Pesos = montarPesos(a.prazo.PctNoPrazo, a.entrega.PctRecebido, nPreco, nDev)
	f.SemDados = a.avaliadas == 0
	if !f.SemDados {
		f.Nota = notaDeCriterios(f.Pesos)
	}
	return f
}

func janela(meses int) (de, ate time.Time) {
	hoje, _ := br.DataISO(br.Hoje())
	return hoje.AddDate(0, -meses, 0), hoje
}

// fichaVazia é a resposta de um fornecedor sem nenhuma compra no período.
func fichaVazia(id uuid.UUID, nome string, meses int, de, ate time.Time, verPreco bool) DesempenhoFornecedor {
	a := &agregado{nome: nome, divergentes: map[uuid.UUID]*divergenteAcum{}}
	a.entrega.Divergentes = []DesempenhoDivergente{}
	return a.ficha(id, meses, de, ate, verPreco)
}

// DesempenhoFornecedor devolve a ficha de desempenho de um fornecedor da empresa.
func (s *Service) DesempenhoFornecedor(ctx context.Context, id uuid.UUID, fl FiltroDesempenho) (DesempenhoFornecedor, error) {
	if err := perms.Require(ctx, permDesempenhoFornecedor); err != nil {
		return DesempenhoFornecedor{}, err
	}
	meses, err := fl.meses()
	if err != nil {
		return DesempenhoFornecedor{}, err
	}
	de, ate := janela(meses)
	verPreco := perms.PodeVerCustos(ctx)
	var out DesempenhoFornecedor
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var nome string
		err := tx.QueryRow(ctx, `SELECT coalesce(nome, razao_social, '') FROM pessoas WHERE id = $1 AND papel = 'fornecedor' AND deleted_at IS NULL`, id).Scan(&nome)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Fornecedor")
		}
		if err != nil {
			return err
		}
		ag, parcial, err := calcularDesempenho(ctx, tx, []uuid.UUID{id}, de, ate, verPreco)
		if err != nil {
			return err
		}
		if a := ag[id]; a != nil {
			out = a.ficha(id, meses, de, ate, verPreco)
		} else {
			out = fichaVazia(id, nome, meses, de, ate, verPreco)
		}
		out.Nome = nome
		out.VisaoParcial = parcial
		return nil
	})
	return out, err
}

// ListarDesempenhoFornecedores devolve a nota de cada fornecedor com compra no período (coluna «Nota» da lista).
func (s *Service) ListarDesempenhoFornecedores(ctx context.Context, fl FiltroDesempenhoLista) (DesempenhoLista, error) {
	if err := perms.Require(ctx, permDesempenhoFornecedor); err != nil {
		return DesempenhoLista{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "fornecedor_id", len(fl.FornecedorIDs), texto.MaxIDsLote, "A lista de fornecedores") {
		return DesempenhoLista{}, f.Err()
	}
	meses, err := fl.meses()
	if err != nil {
		return DesempenhoLista{}, err
	}
	de, ate := janela(meses)
	verPreco := perms.PodeVerCustos(ctx)
	out := DesempenhoLista{Meses: meses, PrecoOculto: !verPreco, Items: []DesempenhoResumo{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		ag, parcial, err := calcularDesempenho(ctx, tx, fl.FornecedorIDs, de, ate, verPreco)
		if err != nil {
			return err
		}
		out.VisaoParcial = parcial
		for id, a := range ag {
			f := a.ficha(id, meses, de, ate, verPreco)
			out.Items = append(out.Items, DesempenhoResumo{FornecedorID: f.FornecedorID, Nome: f.Nome, Compras: f.Compras, SemDados: f.SemDados, Nota: f.Nota})
		}
		return nil
	})
	sort.Slice(out.Items, func(i, j int) bool { return br.CompararNome(out.Items[i].Nome, out.Items[j].Nome) < 0 })
	return out, err
}
