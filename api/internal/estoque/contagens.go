package estoque

import (
	"bytes"
	"context"
	"fmt"
	"nitrous/api/internal/platform/acesso"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// LX-08: contagem de estoque (inventário) por leitor.
//
//   - Uma contagem é uma sessão por loja (e área). Vários contadores bipam produtos e informam a quantidade. A contagem é CEGA: quem conta
//     (estoque.contagens.contar) nunca recebe o saldo do sistema, nem pela API nem pelo MCP; só a gerência (estoque.contagens.ver) vê a proposta.
//   - A leitura guarda a hora do bip. Ao fechar, o saldo do sistema no bip é refeito (saldo agora menos o que se movimentou depois do bip) e o
//     ajuste é «contado − saldo no bip»: o que a loja vendeu enquanto se contava não vira falta, nem a venda «come» a contagem. Quando há mais de
//     uma leitura do mesmo produto, vale a hora da última.
//   - Diferença acima de 20 % do saldo ou de R$ 100 (por produto) só fecha depois que quem tem estoque.contagens.aprovar (pessoa logada) aprova.
//   - O ajuste só entra por movimento.Aplicar (origem «contagem») e o desfazer, em até 24 h, estorna pelo mesmo caminho (origem «estorno_contagem»).
const (
	permContagemVer    = "estoque.contagens.ver"
	permContagemContar = "estoque.contagens.contar"
	permContagemGerir  = "estoque.contagens.gerir"
	permContagemAprova = "estoque.contagens.aprovar"

	// ContagemLimitePct e ContagemLimiteValor: a diferença acima de qualquer um dos dois pede a aprovação do gerente (decisão do Rafael, 29/11/2026).
	ContagemLimitePct   = 20
	ContagemLimiteValor = 100
	// ContagemDesfazerHoras é o prazo para desfazer uma contagem fechada.
	ContagemDesfazerHoras = 24

	// CodigoAprovacaoContagem é o código do 409 de quem tenta fechar com diferença grande sem aprovação.
	CodigoAprovacaoContagem = "aprovacao_necessaria"
)

// ---------- tipos ----------

type ContagemInput struct {
	Nome       string `json:"nome" minLength:"1" maxLength:"80" doc:"Nome da contagem, ex.: «Inventário de novembro»"`
	Area       string `json:"area,omitempty" required:"false" maxLength:"80" doc:"Área ou corredor contado (opcional)"`
	LojaID     string `json:"loja_id,omitempty" required:"false" doc:"Padrão: a loja atual"`
	Observacao string `json:"observacao,omitempty" required:"false" maxLength:"500" jsonschema:"observações da contagem, opcional"`
}

type ContagemResumo struct {
	ID           uuid.UUID  `json:"id"`
	Numero       int64      `json:"numero"`
	LojaID       uuid.UUID  `json:"loja_id"`
	LojaNome     string     `json:"loja_nome"`
	Nome         string     `json:"nome"`
	Area         string     `json:"area"`
	Observacao   string     `json:"observacao"`
	Status       string     `json:"status" enum:"aberta,fechada,desfeita,cancelada"`
	IniciadaEm   time.Time  `json:"iniciada_em"`
	CriadaPor    string     `json:"criada_por"`
	FechadaEm    *time.Time `json:"fechada_em" required:"false"`
	FechadaPor   string     `json:"fechada_por"`
	DesfeitaEm   *time.Time `json:"desfeita_em" required:"false"`
	DesfeitaPor  string     `json:"desfeita_por"`
	Produtos     int        `json:"produtos" doc:"Produtos com leitura"`
	Leituras     int        `json:"leituras"`
	Contadores   int        `json:"contadores"`
	ComDiferenca int        `json:"com_diferenca" doc:"Só fechadas: produtos que foram ajustados"`
	Sobra        string     `json:"sobra" doc:"Só fechadas, em R$ pelo custo; vazio sem relatorios.custos.ver"`
	Perda        string     `json:"perda" doc:"Só fechadas, em R$ pelo custo (negativo); vazio sem relatorios.custos.ver"`
	PodeDesfazer bool       `json:"pode_desfazer"`
	DesfazerAte  *time.Time `json:"desfazer_ate" required:"false" doc:"Até quando é possível desfazer (24 h depois de fechar)"`
}

type ContagemContador struct {
	Nome       string `json:"nome"`
	Quantidade string `json:"quantidade"`
}

type ContagemItem struct {
	ItemID           uuid.UUID          `json:"item_id"`
	Nome             string             `json:"nome"`
	Variacao         string             `json:"variacao"`
	Codigo           string             `json:"codigo"`
	Unidade          string             `json:"unidade"`
	SaldoBip         string             `json:"saldo_bip" doc:"Saldo do sistema no momento da última leitura"`
	VendidoMeio      string             `json:"vendido_meio" doc:"Saída líquida entre a leitura e o momento atual (negativo se entrou mercadoria)"`
	Contado          string             `json:"contado" doc:"Soma do que os contadores informaram (após um pedido de recontagem, valem apenas as novas leituras)"`
	Ajuste           string             `json:"ajuste" doc:"Contado menos o saldo na leitura: positivo é sobra, negativo é falta"`
	CustoUnit        string             `json:"custo_unit" doc:"Vazio sem relatorios.custos.ver" sensivel:"custo"`
	Valor            string             `json:"valor" doc:"Ajuste × custo; vazio sem relatorios.custos.ver"`
	PrecisaAprovacao bool               `json:"precisa_aprovacao" doc:"Diferença acima de 20 % do saldo ou de R$ 100"`
	Aprovado         bool               `json:"aprovado"`
	AprovadoPor      string             `json:"aprovado_por"`
	Recontagem       bool               `json:"recontagem" doc:"A gerência solicitou recontagem: valem apenas as leituras feitas após o pedido"`
	Leituras         int                `json:"leituras"`
	LidoEm           *time.Time         `json:"lido_em" required:"false" doc:"Hora do último bip"`
	Contadores       []ContagemContador `json:"contadores"`
	Situacao         string             `json:"situacao" enum:"bateu,diferenca,aprovar,ajustada,desfeita"`
	Localizacao      string             `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque (apenas com a chave ativada)"`
	FotoID           *uuid.UUID         `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

type ContagemRegra struct {
	LimitePct   int `json:"limite_pct"`
	LimiteValor int `json:"limite_valor"`
}

type ContagemDetalhe struct {
	ContagemResumo
	Regra      ContagemRegra      `json:"regra"`
	Pendentes  int                `json:"pendentes_aprovacao" doc:"Produtos com diferença grande ainda sem aprovação"`
	Itens      []ContagemItem     `json:"itens"`
	Sugeridos  []ContagemSugerido `json:"sugeridos" doc:"Contagem cíclica (EST-01): os produtos da rodada aceita, com o motivo; vazio nas outras contagens"`
	Atualizado time.Time          `json:"calculado_em"`
}

type FiltroContagens struct {
	Periodo
	LojaID  string `query:"loja_id" doc:"Padrão: loja atual"`
	Status  string `query:"status" enum:"aberta,fechada,desfeita,cancelada," doc:"Vazio: todas"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" minimum:"1" maximum:"200"`
}

// ContagemAberta é o que quem conta enxerga de uma contagem: sem totais e sem saldo.
type ContagemAberta struct {
	ID         uuid.UUID `json:"id"`
	Numero     int64     `json:"numero"`
	LojaID     uuid.UUID `json:"loja_id"`
	LojaNome   string    `json:"loja_nome"`
	Nome       string    `json:"nome"`
	Area       string    `json:"area"`
	IniciadaEm time.Time `json:"iniciada_em"`
}

type ContagemProduto struct {
	ItemID         uuid.UUID  `json:"item_id"`
	Nome           string     `json:"nome"`
	Variacao       string     `json:"variacao"`
	Codigo         string     `json:"codigo"`
	CodigoBarras   string     `json:"codigo_barras"`
	Unidade        string     `json:"unidade"`
	Fator          string     `json:"fator" doc:"Unidades da embalagem cujo código foi lido (1 = unidade)"`
	EmbalagemSigla string     `json:"embalagem_sigla"`
	Localizacao    string     `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque (apenas com a chave ativada)"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

type ContagemLeituraInput struct {
	ItemID     uuid.UUID  `json:"item_id" jsonschema:"id (uuid) do produto contado"`
	Quantidade string     `json:"quantidade" doc:"Quantidade contada, em unidades do produto. Aceita vírgula: 2,5"`
	Modo       string     `json:"modo,omitempty" required:"false" enum:"somar,substituir," doc:"somar (padrão) acrescenta ao que este usuário já contou do produto; substituir sobrescreve"`
	Chave      string     `json:"chave" minLength:"1" maxLength:"80" doc:"Chave única da leitura (a Idempotency-Key da fila do aparelho): repetir o envio não duplica"`
	LidaEm     *time.Time `json:"lida_em,omitempty" required:"false" doc:"Hora do bip no relógio do aparelho"`
	EnviadoEm  *time.Time `json:"enviado_em,omitempty" required:"false" doc:"Hora do envio no relógio do aparelho: corrige o relógio incorreto de quem conta sem conexão"`
}

// ContagemLeitura é o recibo da leitura: nunca traz saldo.
type ContagemLeitura struct {
	ID         uuid.UUID `json:"id"`
	ItemID     uuid.UUID `json:"item_id"`
	Nome       string    `json:"nome"`
	Quantidade string    `json:"quantidade"`
	Modo       string    `json:"modo"`
	LidaEm     time.Time `json:"lida_em"`
	Repetida   bool      `json:"repetida" doc:"A mesma chave já tinha sido recebida: nada foi gravado novamente"`
}

type ContagemMinhaLeitura struct {
	ContagemLeitura
	MeuTotal string     `json:"meu_total" doc:"O que esta pessoa já contou do produto nesta contagem"`
	FotoID   *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

type ContagemMinhas struct {
	Contagem ContagemAberta         `json:"contagem"`
	Leituras []ContagemMinhaLeitura `json:"leituras" doc:"As 200 leituras mais recentes desta pessoa"`
	Contados []uuid.UUID            `json:"contados" doc:"Produtos com leitura desta pessoa nesta contagem, todos, e não só os das leituras devolvidas (sem saldo)"`
	Recontar []ContagemProduto      `json:"recontar" doc:"Produtos que a gerência pediu para contar novamente (sem saldo)"`
	Rodada   []ContagemProduto      `json:"rodada" doc:"Contagem cíclica: produtos da rodada que ninguém leu ainda (sem saldo)"`
}

type FecharContagemInput struct {
	AprovarDivergencias bool `json:"aprovar_divergencias,omitempty" required:"false" doc:"Aprova em conjunto, em nome de quem fecha, os produtos com diferença grande (exige estoque.contagens.aprovar e usuário conectado)"`
}

// ---------- consolidação (função pura: testada sem banco) ----------

type leituraRow struct {
	id      uuid.UUID
	item    uuid.UUID
	contado *uuid.UUID
	nome    string
	qtd     decimal.Decimal
	modo    string
	lida    time.Time
}

type consolidado struct {
	total     decimal.Decimal
	ref       time.Time
	leituras  int
	porPessoa map[string]decimal.Decimal
	ordem     []string
}

// consolidar soma as leituras por produto. Cada pessoa tem o seu total (modo substituir troca o dela); o do produto é a soma das pessoas.
// recontar diz, por produto, desde quando as leituras valem (anteriores a isso são ignoradas).
func consolidar(ls []leituraRow, recontar map[uuid.UUID]time.Time) map[uuid.UUID]*consolidado {
	ordenadas := append([]leituraRow(nil), ls...)
	sort.SliceStable(ordenadas, func(i, j int) bool {
		if !ordenadas[i].lida.Equal(ordenadas[j].lida) {
			return ordenadas[i].lida.Before(ordenadas[j].lida)
		}
		return ordenadas[i].id.String() < ordenadas[j].id.String()
	})
	out := map[uuid.UUID]*consolidado{}
	for _, l := range ordenadas {
		if desde, ok := recontar[l.item]; ok && l.lida.Before(desde) {
			continue
		}
		c := out[l.item]
		if c == nil {
			c = &consolidado{porPessoa: map[string]decimal.Decimal{}}
			out[l.item] = c
		}
		quem := l.nome
		if l.contado != nil {
			quem = l.contado.String()
		}
		if _, ok := c.porPessoa[quem]; !ok {
			c.ordem = append(c.ordem, quem)
		}
		if l.modo == "substituir" {
			c.porPessoa[quem] = l.qtd
		} else {
			c.porPessoa[quem] = c.porPessoa[quem].Add(l.qtd)
		}
		c.leituras++
		if l.lida.After(c.ref) {
			c.ref = l.lida
		}
	}
	for _, c := range out {
		for _, v := range c.porPessoa {
			c.total = c.total.Add(v)
		}
	}
	return out
}

// precisaAprovacao: diferença acima de 20 % do saldo no bip ou de R$ 100. Saldo zero ou negativo com diferença conta como 100 %.
func precisaAprovacao(saldoBip, ajuste, custo decimal.Decimal) bool {
	if ajuste.IsZero() {
		return false
	}
	valor := ajuste.Abs().Mul(custo)
	if valor.GreaterThan(decimal.NewFromInt(ContagemLimiteValor)) {
		return true
	}
	if !saldoBip.IsPositive() {
		return true
	}
	return ajuste.Abs().Mul(decimal.NewFromInt(100)).Div(saldoBip).GreaterThan(decimal.NewFromInt(ContagemLimitePct))
}

// ---------- leitura do banco ----------

func podeVerCustosContagem(ctx context.Context) bool { return perms.PodeVerCustos(ctx) }

const colsContagem = `c.id, c.numero, c.loja_id, l.nome, c.nome, c.area, c.observacao, c.status, c.iniciada_em, c.criada_por_nome, c.fechada_em, c.fechada_por_nome, c.desfeita_em, c.desfeita_por_nome`

func scanContagem(r pgx.Row) (ContagemResumo, error) {
	var c ContagemResumo
	err := r.Scan(&c.ID, &c.Numero, &c.LojaID, &c.LojaNome, &c.Nome, &c.Area, &c.Observacao, &c.Status, &c.IniciadaEm, &c.CriadaPor, &c.FechadaEm, &c.FechadaPor, &c.DesfeitaEm, &c.DesfeitaPor)
	return c, err
}

// completarContagem soma o que a lista mostra de cada contagem (produtos, leituras, contadores e, depois de fechada, o resultado).
func completarContagem(ctx context.Context, tx pgx.Tx, c *ContagemResumo) error {
	if err := tx.QueryRow(ctx, `SELECT count(DISTINCT item_id), count(*), count(DISTINCT coalesce(contador_id::text, contador_nome)) FROM contagem_leituras WHERE contagem_id = $1`, c.ID).
		Scan(&c.Produtos, &c.Leituras, &c.Contadores); err != nil {
		return err
	}
	c.Sobra, c.Perda = "", ""
	if c.Status == "fechada" || c.Status == "desfeita" {
		var sobra, perda decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE ajuste <> 0),
			coalesce(sum(ajuste * custo_unit) FILTER (WHERE ajuste > 0), 0), coalesce(sum(ajuste * custo_unit) FILTER (WHERE ajuste < 0), 0)
			FROM contagem_itens WHERE contagem_id = $1 AND contado IS NOT NULL`, c.ID).Scan(&c.ComDiferenca, &sobra, &perda)
		if err != nil {
			return err
		}
		if podeVerCustosContagem(ctx) {
			c.Sobra, c.Perda = s2(sobra), s2(perda)
		}
	}
	if c.Status == "fechada" && c.FechadaEm != nil {
		ate := c.FechadaEm.Add(ContagemDesfazerHoras * time.Hour)
		c.DesfazerAte = &ate
		c.PodeDesfazer = time.Now().Before(ate)
	}
	return nil
}

func carregarContagem(ctx context.Context, tx pgx.Tx, id uuid.UUID, trava bool) (ContagemResumo, error) {
	q := `SELECT ` + colsContagem + ` FROM contagens c JOIN lojas l ON l.id = c.loja_id WHERE c.id = $1`
	if trava {
		q += ` FOR UPDATE OF c`
	}
	c, err := scanContagem(tx.QueryRow(ctx, q, id))
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Contagem")
	}
	if err != nil {
		return c, err
	}
	// quem não tem acesso à loja não vê a contagem
	return c, perms.RequireLoja(ctx, tx, c.LojaID)
}

// A busca usa db.SQLContavel (o produto-pai abre as variações); a leitura e a contagem cíclica (EST-01), db.SQLFolhaContavel.
const (
	sqlContavel      = db.SQLContavel
	sqlFolhaContavel = db.SQLFolhaContavel
)

type infoContagem struct {
	nome, variacao, codigo, unidade, localizacao string
	custo                                        decimal.Decimal
}

func infoItensContagem(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]infoContagem, error) {
	out := map[uuid.UUID]infoContagem{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT i.id, i.nome, coalesce(i.variacao, ''), i.codigo, coalesce(u.sigla, ''), app_localizacao_estoque(i.id), `+movimento.CustoLojaSQL("$2")+`
		FROM itens i LEFT JOIN unidades u ON u.id = i.unidade_id WHERE i.id = ANY($1)`, ids, loja)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var x infoContagem
		if err := rows.Scan(&id, &x.nome, &x.variacao, &x.codigo, &x.unidade, &x.localizacao, &x.custo); err != nil {
			return nil, err
		}
		out[id] = x
	}
	return out, rows.Err()
}

func leiturasDaContagem(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]leituraRow, error) {
	rows, err := tx.Query(ctx, `SELECT id, item_id, contador_id, contador_nome, quantidade, modo, lida_em FROM contagem_leituras WHERE contagem_id = $1`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (leituraRow, error) {
		var l leituraRow
		return l, r.Scan(&l.id, &l.item, &l.contado, &l.nome, &l.qtd, &l.modo, &l.lida)
	})
}

type decisaoItem struct {
	recontar    *time.Time
	aprovado    bool
	aprovadoPor string
	aprovadoDe  *decimal.Decimal
	lancado     bool
	saldoBip    *decimal.Decimal
	vendidoMeio *decimal.Decimal
	contado     *decimal.Decimal
	ajuste      *decimal.Decimal
	custo       *decimal.Decimal
}

func decisoesDaContagem(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[uuid.UUID]decisaoItem, error) {
	rows, err := tx.Query(ctx, `SELECT item_id, recontar_desde, aprovado_em IS NOT NULL, aprovado_por_nome, aprovado_contado, lancado, saldo_bip, vendido_meio, contado, ajuste, custo_unit
		FROM contagem_itens WHERE contagem_id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]decisaoItem{}
	for rows.Next() {
		var item uuid.UUID
		var d decisaoItem
		if err := rows.Scan(&item, &d.recontar, &d.aprovado, &d.aprovadoPor, &d.aprovadoDe, &d.lancado, &d.saldoBip, &d.vendidoMeio, &d.contado, &d.ajuste, &d.custo); err != nil {
			return nil, err
		}
		out[item] = d
	}
	return out, rows.Err()
}

// proposta refaz a proposta de ajuste de uma contagem aberta: consolida as leituras e, para cada produto, refaz o saldo do sistema na hora do último bip.
// Com travar, trava a linha de saldo de cada produto (o fechamento lê e lança na mesma transação, sem venda no meio).
func proposta(ctx context.Context, tx pgx.Tx, c ContagemResumo, travar bool) ([]ContagemItem, error) {
	ls, err := leiturasDaContagem(ctx, tx, c.ID)
	if err != nil {
		return nil, err
	}
	decs, err := decisoesDaContagem(ctx, tx, c.ID)
	if err != nil {
		return nil, err
	}
	recontar := map[uuid.UUID]time.Time{}
	for id, d := range decs {
		if d.recontar != nil {
			recontar[id] = *d.recontar
		}
	}
	cons := consolidar(ls, recontar)
	ids := make([]uuid.UUID, 0, len(cons)+len(decs))
	seen := map[uuid.UUID]bool{}
	for id := range cons {
		ids = append(ids, id)
		seen[id] = true
	}
	// produto com recontagem pedida e ainda sem leitura nova continua na lista (sem contagem)
	for id, d := range decs {
		if d.recontar != nil && !seen[id] {
			ids = append(ids, id)
		}
	}
	// Contagens diferentes podem fechar para os mesmos produtos na mesma loja.
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	info, err := infoItensContagem(ctx, tx, c.LojaID, ids)
	if err != nil {
		return nil, err
	}
	verCustos := podeVerCustosContagem(ctx)
	out := make([]ContagemItem, 0, len(ids))
	for _, id := range ids {
		x := info[id]
		it := ContagemItem{ItemID: id, Nome: x.nome, Variacao: x.variacao, Codigo: x.codigo, Unidade: x.unidade, Localizacao: x.localizacao, Contadores: []ContagemContador{}}
		d := decs[id]
		it.Recontagem = d.recontar != nil
		cs := cons[id]
		if cs == nil {
			it.Situacao = "diferenca"
			out = append(out, it)
			continue
		}
		it.Leituras = cs.leituras
		ref := cs.ref
		it.LidoEm = &ref
		for _, quem := range cs.ordem {
			it.Contadores = append(it.Contadores, ContagemContador{Nome: nomeDoContador(ls, quem), Quantidade: qtdStr(cs.porPessoa[quem])})
		}
		var atual decimal.Decimal
		q := `SELECT coalesce((SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2` + map[bool]string{true: ` FOR UPDATE`, false: ``}[travar] + `), 0)`
		if err := tx.QueryRow(ctx, q, id, c.LojaID).Scan(&atual); err != nil {
			return nil, err
		}
		var mov decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(CASE tipo WHEN 'entrada' THEN quantidade ELSE -quantidade END), 0) FROM estoque_movimentos
			WHERE item_id = $1 AND loja_id = $2 AND created_at > $3 AND NOT (origem IN ('contagem', 'estorno_contagem') AND origem_id = $4)`,
			id, c.LojaID, ref, c.ID).Scan(&mov); err != nil {
			return nil, err
		}
		saldoBip := atual.Sub(mov)
		ajuste := cs.total.Sub(saldoBip)
		it.SaldoBip, it.VendidoMeio, it.Contado, it.Ajuste = qtdStr(saldoBip), qtdStr(mov.Neg()), qtdStr(cs.total), qtdStr(ajuste)
		if verCustos {
			it.CustoUnit, it.Valor = x.custo.Round(4).String(), s2(ajuste.Mul(x.custo))
		}
		it.PrecisaAprovacao = precisaAprovacao(saldoBip, ajuste, x.custo)
		it.Aprovado = d.aprovado && d.aprovadoDe != nil && d.aprovadoDe.Equal(cs.total)
		if it.Aprovado {
			it.AprovadoPor = d.aprovadoPor
		}
		switch {
		case ajuste.IsZero():
			it.Situacao = "bateu"
		case it.PrecisaAprovacao && !it.Aprovado:
			it.Situacao = "aprovar"
		default:
			it.Situacao = "diferenca"
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].LidoEm != nil && out[j].LidoEm != nil && !out[i].LidoEm.Equal(*out[j].LidoEm) {
			return out[i].LidoEm.After(*out[j].LidoEm)
		}
		return out[i].Nome < out[j].Nome
	})
	return out, nil
}

func nomeDoContador(ls []leituraRow, quem string) string {
	for _, l := range ls {
		if (l.contado != nil && l.contado.String() == quem) || l.nome == quem {
			if l.nome != "" {
				return l.nome
			}
		}
	}
	return "Contador"
}

func qtdStr(d decimal.Decimal) string { return d.Round(3).String() }

// itensFechados lê o que o fechamento gravou, para mostrar a contagem fechada ou desfeita.
func itensFechados(ctx context.Context, tx pgx.Tx, c ContagemResumo) ([]ContagemItem, error) {
	decs, err := decisoesDaContagem(ctx, tx, c.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(decs))
	for id, d := range decs {
		if d.contado != nil {
			ids = append(ids, id)
		}
	}
	info, err := infoItensContagem(ctx, tx, c.LojaID, ids)
	if err != nil {
		return nil, err
	}
	ls, err := leiturasDaContagem(ctx, tx, c.ID)
	if err != nil {
		return nil, err
	}
	recontar := map[uuid.UUID]time.Time{}
	for id, d := range decs {
		if d.recontar != nil {
			recontar[id] = *d.recontar
		}
	}
	cons := consolidar(ls, recontar)
	verCustos := podeVerCustosContagem(ctx)
	out := make([]ContagemItem, 0, len(ids))
	for _, id := range ids {
		d, x := decs[id], info[id]
		it := ContagemItem{ItemID: id, Nome: x.nome, Variacao: x.variacao, Codigo: x.codigo, Unidade: x.unidade, Localizacao: x.localizacao, Contadores: []ContagemContador{},
			SaldoBip: qtdStr(*d.saldoBip), VendidoMeio: qtdStr(*d.vendidoMeio), Contado: qtdStr(*d.contado), Ajuste: qtdStr(*d.ajuste),
			Aprovado: d.aprovado, AprovadoPor: d.aprovadoPor, Recontagem: d.recontar != nil}
		if d.custo != nil {
			it.PrecisaAprovacao = precisaAprovacao(*d.saldoBip, *d.ajuste, *d.custo)
			if verCustos {
				it.CustoUnit, it.Valor = d.custo.Round(4).String(), s2(d.ajuste.Mul(*d.custo))
			}
		}
		if cs := cons[id]; cs != nil {
			it.Leituras = cs.leituras
			ref := cs.ref
			it.LidoEm = &ref
			for _, quem := range cs.ordem {
				it.Contadores = append(it.Contadores, ContagemContador{Nome: nomeDoContador(ls, quem), Quantidade: qtdStr(cs.porPessoa[quem])})
			}
		}
		switch {
		case c.Status == "desfeita" && d.lancado:
			it.Situacao = "desfeita"
		case d.ajuste.IsZero():
			it.Situacao = "bateu"
		default:
			it.Situacao = "ajustada"
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].LidoEm != nil && out[j].LidoEm != nil && !out[i].LidoEm.Equal(*out[j].LidoEm) {
			return out[i].LidoEm.After(*out[j].LidoEm)
		}
		return out[i].Nome < out[j].Nome
	})
	return out, nil
}

func montarDetalhe(ctx context.Context, tx pgx.Tx, c ContagemResumo, travar bool) (ContagemDetalhe, error) {
	if err := completarContagem(ctx, tx, &c); err != nil {
		return ContagemDetalhe{}, err
	}
	d := ContagemDetalhe{ContagemResumo: c, Regra: ContagemRegra{LimitePct: ContagemLimitePct, LimiteValor: ContagemLimiteValor}, Atualizado: time.Now()}
	var err error
	d.Sugeridos = []ContagemSugerido{}
	if c.Status == "aberta" {
		d.Itens, err = proposta(ctx, tx, c, travar)
		for _, it := range d.Itens {
			if it.Situacao == "aprovar" {
				d.Pendentes++
			}
		}
	} else if c.Status == "cancelada" {
		d.Itens = []ContagemItem{}
	} else {
		d.Itens, err = itensFechados(ctx, tx, c)
	}
	if err == nil && !perms.Has(ctx, permContagemVer) {
		// quem só gere (ex.: chave MCP de escrita) não recebe saldo, diferença nem valores: a conferência segue cega
		d.Itens = []ContagemItem{}
	}
	if err == nil && perms.Has(ctx, permContagemVer) {
		d.Sugeridos, err = sugeridosDaContagem(ctx, tx, c.ID)
	}
	if err == nil {
		err = anexo.PreencherFotos(ctx, tx, d.Itens, func(l *ContagemItem) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID })
	}
	return d, err
}

// ---------- gerência ----------

func (s *Service) AbrirContagem(ctx context.Context, in ContagemInput) (ContagemDetalhe, error) {
	if err := perms.Require(ctx, permContagemGerir); err != nil {
		return ContagemDetalhe{}, err
	}
	var out ContagemDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		id, err := inserirContagem(ctx, tx, in)
		if err != nil {
			return err
		}
		c, err := carregarContagem(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, err = montarDetalhe(ctx, tx, c, false)
		return err
	})
	return out, err
}

// inserirContagem abre a sessão de contagem (número, linha e auditoria). É o único caminho que cria uma contagem: a abertura
// manual e a contagem cíclica sugerida (EST-01) passam por aqui.
func inserirContagem(ctx context.Context, tx pgx.Tx, in ContagemInput) (uuid.UUID, error) {
	loja, err := lojaDe(ctx, tx, in.LojaID)
	if err != nil {
		return uuid.Nil, err
	}
	nome := strings.TrimSpace(in.Nome)
	if nome == "" {
		return uuid.Nil, apperr.Invalid(map[string]string{"nome": "Informe um nome para a contagem."})
	}
	numero, err := db.NextCodigo(ctx, tx, "contagem:"+loja.String())
	if err != nil {
		return uuid.Nil, err
	}
	p := authctx.Atual(ctx)
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO contagens (id, loja_id, numero, nome, area, observacao, criada_por, criada_por_nome) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, loja, numero, nome, strings.TrimSpace(in.Area), strings.TrimSpace(in.Observacao), p.AtorID(), p.Nome); err != nil {
		return uuid.Nil, err
	}
	return id, audit.Log(ctx, tx, "contagem_estoque", id, "aberta", map[string]any{"numero": numero, "nome": nome})
}

func (s *Service) ListarContagens(ctx context.Context, fl FiltroContagens) (Pagina[ContagemResumo], error) {
	if err := perms.Require(ctx, permContagemVer); err != nil {
		return Pagina[ContagemResumo]{}, err
	}
	page, per := s.paginar(ctx, fl.Page, fl.PerPage)
	out := Pagina[ContagemResumo]{Items: []ContagemResumo{}, Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		de, ate, err := fl.limites()
		if err != nil {
			return err
		}
		base := ` FROM contagens c JOIN lojas l ON l.id = c.loja_id WHERE c.loja_id = $1 AND ($2 = '' OR c.status = $2)`
		per2 := ` AND ($3::date IS NULL OR c.iniciada_em >= $3::date) AND ($4::date IS NULL OR c.iniciada_em < $4::date)`
		if err := tx.QueryRow(ctx, `SELECT count(*)`+base+per2, loja, fl.Status, de, ate).Scan(&out.Total); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT max(c.iniciada_em)`+base, loja, fl.Status).Scan(&out.UltimoEm); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colsContagem+base+per2+` ORDER BY c.iniciada_em DESC`+db.Janela{Page: page, Per: out.PerPage}.SQL(), loja, fl.Status, de, ate)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContagemResumo, error) { return scanContagem(r) })
		if err != nil {
			return err
		}
		for i := range out.Items {
			if err := completarContagem(ctx, tx, &out.Items[i]); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

func (s *Service) ObterContagem(ctx context.Context, id uuid.UUID) (ContagemDetalhe, error) {
	if err := perms.Require(ctx, permContagemVer); err != nil {
		return ContagemDetalhe{}, err
	}
	var out ContagemDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarContagem(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, err = montarDetalhe(ctx, tx, c, false)
		return err
	})
	return out, err
}

// PedirRecontagem manda contar de novo os produtos (a contagem anterior deles deixa de valer e a aprovação cai).
func (s *Service) PedirRecontagem(ctx context.Context, id uuid.UUID, itensIDs []uuid.UUID) (ContagemDetalhe, error) {
	if err := perms.Require(ctx, permContagemGerir); err != nil {
		return ContagemDetalhe{}, err
	}
	var out ContagemDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarContagem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if c.Status != "aberta" {
			return apperr.Conflict("A recontagem só pode ser solicitada em uma contagem aberta.")
		}
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "item_ids", "produtos", itensIDs...); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		for _, item := range itensIDs {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM contagem_leituras WHERE contagem_id = $1 AND item_id = $2`, id, item).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return apperr.InvalidMsg("Algum produto ainda não foi contado nesta contagem.")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO contagem_itens (id, contagem_id, item_id, recontar_desde) VALUES ($1, $2, $3, clock_timestamp())
				ON CONFLICT (contagem_id, item_id) DO UPDATE SET recontar_desde = clock_timestamp(), aprovado_em = NULL, aprovado_por = NULL, aprovado_por_nome = '', aprovado_contado = NULL`,
				uuid.Must(uuid.NewV7()), id, item); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "contagem_estoque", id, "recontagem", map[string]any{"itens": len(itensIDs)}); err != nil {
			return err
		}
		out, err = montarDetalhe(ctx, tx, c, false)
		return err
	})
	return out, err
}

// AprovarDiferenca é a decisão do gerente sobre um produto com diferença grande. Só pessoa logada decide (chave de API e MCP nunca).
func (s *Service) AprovarDiferenca(ctx context.Context, id, item uuid.UUID) (ContagemDetalhe, error) {
	if err := perms.RequireHumano(ctx, permContagemAprova, "Somente um usuário conectado pode aprovar a diferença de uma contagem. Chave de API e MCP não decidem."); err != nil {
		return ContagemDetalhe{}, err
	}
	var out ContagemDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarContagem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if c.Status != "aberta" {
			return apperr.Conflict("A aprovação só é possível em uma contagem aberta.")
		}
		itens, err := proposta(ctx, tx, c, false)
		if err != nil {
			return err
		}
		var alvo *ContagemItem
		for i := range itens {
			if itens[i].ItemID == item {
				alvo = &itens[i]
			}
		}
		if alvo == nil || alvo.Contado == "" {
			return apperr.InvalidMsg("Este produto não foi contado nesta contagem.")
		}
		if !alvo.PrecisaAprovacao {
			return apperr.InvalidMsg("A diferença deste produto está dentro do limite e não precisa de aprovação.")
		}
		if err := gravarAprovacao(ctx, tx, id, item, alvo.Contado); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contagem_estoque", id, "diferenca_aprovada", map[string]any{"item_id": item, "ajuste": alvo.Ajuste}); err != nil {
			return err
		}
		out, err = montarDetalhe(ctx, tx, c, false)
		return err
	})
	return out, err
}

func gravarAprovacao(ctx context.Context, tx pgx.Tx, id, item uuid.UUID, contado string) error {
	p := authctx.Atual(ctx)
	_, err := tx.Exec(ctx, `INSERT INTO contagem_itens (id, contagem_id, item_id, aprovado_em, aprovado_por, aprovado_por_nome, aprovado_contado)
		VALUES ($1, $2, $3, clock_timestamp(), $4, $5, $6::numeric)
		ON CONFLICT (contagem_id, item_id) DO UPDATE SET aprovado_em = clock_timestamp(), aprovado_por = $4, aprovado_por_nome = $5, aprovado_contado = $6::numeric`,
		uuid.Must(uuid.NewV7()), id, item, p.AtorID(), p.Nome, contado)
	return err
}

func (s *Service) CancelarContagem(ctx context.Context, id uuid.UUID) (ContagemDetalhe, error) {
	if err := perms.Require(ctx, permContagemGerir); err != nil {
		return ContagemDetalhe{}, err
	}
	var out ContagemDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarContagem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if c.Status != "aberta" {
			return apperr.Conflict("Só é possível cancelar uma contagem aberta.")
		}
		if _, err := tx.Exec(ctx, `UPDATE contagens SET status = 'cancelada', updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contagem_estoque", id, "cancelada", nil); err != nil {
			return err
		}
		c.Status = "cancelada"
		out, err = montarDetalhe(ctx, tx, c, false)
		return err
	})
	return out, err
}

// FecharContagem confere a proposta e lança o ajuste de cada produto pelo movimento.Aplicar, tudo numa transação só.
func (s *Service) FecharContagem(ctx context.Context, id uuid.UUID, in FecharContagemInput) (ContagemDetalhe, error) {
	if err := perms.Require(ctx, permContagemGerir); err != nil {
		return ContagemDetalhe{}, err
	}
	if in.AprovarDivergencias {
		if err := perms.RequireHumano(ctx, permContagemAprova, "Somente um usuário conectado pode aprovar a diferença de uma contagem. Chave de API e MCP não decidem."); err != nil {
			return ContagemDetalhe{}, err
		}
	}
	var out ContagemDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarContagem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if c.Status != "aberta" {
			return apperr.Conflict("Esta contagem já foi fechada.")
		}
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		itensP, err := proposta(ctx, tx, c, true)
		if err != nil {
			return err
		}
		var pendentes []string
		for i := range itensP {
			if itensP[i].Situacao != "aprovar" {
				continue
			}
			if in.AprovarDivergencias {
				if err := gravarAprovacao(ctx, tx, id, itensP[i].ItemID, itensP[i].Contado); err != nil {
					return err
				}
				itensP[i].Aprovado, itensP[i].Situacao = true, "diferenca"
				continue
			}
			pendentes = append(pendentes, itensP[i].Nome)
		}
		if len(pendentes) > 0 {
			return apperr.ConflictCode(CodigoAprovacaoContagem, fmt.Sprintf("%s com diferença acima de %d %% ou de R$ %d %s da aprovação do gerente antes de fechar: %s.", texto.Plural(len(pendentes), "produto", "produtos"), ContagemLimitePct, ContagemLimiteValor, texto.Forma(len(pendentes), "precisa", "precisam"), resumoNomes(pendentes)))
		}
		for _, it := range itensP {
			if it.Recontagem && it.Contado == "" {
				return apperr.Conflict(fmt.Sprintf("A recontagem de %s foi pedida e ainda não foi feita.", it.Nome))
			}
		}
		diferencaTotal := decimal.Zero
		negativo := true // a contagem corrige o saldo para o que existe na prateleira, mesmo que a empresa bloqueie estoque negativo nas vendas
		p := authctx.Atual(ctx)
		for _, it := range itensP {
			if it.Contado == "" {
				continue
			}
			saldoBip, vendido, contado, ajuste := decimal.RequireFromString(it.SaldoBip), decimal.RequireFromString(it.VendidoMeio), decimal.RequireFromString(it.Contado), decimal.RequireFromString(it.Ajuste)
			custo, err := movimento.CustoLoja(ctx, tx, c.LojaID, it.ItemID)
			if err != nil {
				return err
			}
			diferencaTotal = diferencaTotal.Add(ajuste.Abs().Mul(custo))
			if !ajuste.IsZero() {
				tipo := movimento.Entrada
				if ajuste.IsNegative() {
					tipo = movimento.Saida
				}
				desc := fmt.Sprintf("Contagem nº %d: %s", c.Numero, c.Nome)
				if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: c.LojaID, ItemID: it.ItemID, Tipo: tipo, Qtd: ajuste.Abs(), Custo: custo,
					Origem: "contagem", OrigemID: &id, Numero: c.Numero, Desc: desc, PermiteNegativo: negativo}); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO contagem_itens (id, contagem_id, item_id, lancado, saldo_bip, vendido_meio, contado, ajuste, custo_unit)
				VALUES ($1, $2, $3, $9, $4::numeric, $5::numeric, $6::numeric, $7::numeric, $8::numeric)
				ON CONFLICT (contagem_id, item_id) DO UPDATE SET lancado = $9, saldo_bip = $4::numeric, vendido_meio = $5::numeric, contado = $6::numeric, ajuste = $7::numeric, custo_unit = $8::numeric`,
				uuid.Must(uuid.NewV7()), id, it.ItemID, saldoBip.String(), vendido.String(), contado.String(), ajuste.String(), custo.String(), !ajuste.IsZero()); err != nil {
				return err
			}
		}
		if err := acesso.ConferirMedidas(ctx, tx, c.LojaID, id, acesso.Valor("estoque.contagem_diferenca_valor", diferencaTotal.Round(2))); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE contagens SET status = 'fechada', fechada_em = clock_timestamp(), fechada_por = $2, fechada_por_nome = $3, updated_at = now() WHERE id = $1`, id, p.AtorID(), p.Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contagem_estoque", id, "fechada", map[string]any{"numero": c.Numero, "produtos": len(itensP)}); err != nil {
			return err
		}
		c, err = carregarContagem(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, err = montarDetalhe(ctx, tx, c, false)
		return err
	})
	return out, err
}

func resumoNomes(nomes []string) string {
	if len(nomes) > 5 {
		return strings.Join(nomes[:5], ", ") + " e mais " + fmt.Sprint(len(nomes)-5)
	}
	return strings.Join(nomes, ", ")
}

// DesfazerContagem estorna, em até 24 h do fechamento, os ajustes lançados: cada produto sai (ou entra) pela mesma quantidade, sem tocar no que
// se vendeu depois. O estorno é novo movimento (origem «estorno_contagem»); o ajuste original continua no extrato.
func (s *Service) DesfazerContagem(ctx context.Context, id uuid.UUID) (ContagemDetalhe, error) {
	if err := perms.Require(ctx, permContagemGerir); err != nil {
		return ContagemDetalhe{}, err
	}
	var out ContagemDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := carregarContagem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if c.Status != "fechada" || c.FechadaEm == nil {
			return apperr.Conflict("Só é possível desfazer uma contagem fechada que ainda não foi desfeita.")
		}
		if !time.Now().Before(c.FechadaEm.Add(ContagemDesfazerHoras * time.Hour)) {
			return apperr.Conflict(fmt.Sprintf("O prazo de %d horas para desfazer esta contagem expirou.", ContagemDesfazerHoras))
		}
		if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT item_id, ajuste, custo_unit FROM contagem_itens WHERE contagem_id = $1 AND lancado ORDER BY item_id`, id)
		if err != nil {
			return err
		}
		type linha struct {
			item   uuid.UUID
			ajuste decimal.Decimal
			custo  decimal.Decimal
		}
		linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
			var l linha
			return l, r.Scan(&l.item, &l.ajuste, &l.custo)
		})
		if err != nil {
			return err
		}
		for _, l := range linhas {
			tipo := movimento.Saida // desfaz uma sobra tirando; desfaz uma falta repondo
			if l.ajuste.IsNegative() {
				tipo = movimento.Entrada
			}
			if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: c.LojaID, ItemID: l.item, Tipo: tipo, Qtd: l.ajuste.Abs(), Custo: l.custo,
				Origem: "estorno_contagem", OrigemID: &id, Numero: c.Numero, Desc: fmt.Sprintf("Contagem nº %d desfeita: %s", c.Numero, c.Nome),
				PermiteNegativo: true, DeDoc: true}); err != nil {
				return err
			}
		}
		p := authctx.Atual(ctx)
		if _, err := tx.Exec(ctx, `UPDATE contagens SET status = 'desfeita', desfeita_em = clock_timestamp(), desfeita_por = $2, desfeita_por_nome = $3, updated_at = now() WHERE id = $1`, id, p.AtorID(), p.Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contagem_estoque", id, "desfeita", map[string]any{"numero": c.Numero, "produtos": len(linhas)}); err != nil {
			return err
		}
		c, err = carregarContagem(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, err = montarDetalhe(ctx, tx, c, false)
		return err
	})
	return out, err
}

// ---------- quem conta (contagem cega: nada aqui devolve saldo) ----------

func scanAberta(r pgx.Row) (ContagemAberta, error) {
	var c ContagemAberta
	return c, r.Scan(&c.ID, &c.Numero, &c.LojaID, &c.LojaNome, &c.Nome, &c.Area, &c.IniciadaEm)
}

const colsAberta = `c.id, c.numero, c.loja_id, l.nome, c.nome, c.area, c.iniciada_em`

// ContagensAbertas lista as contagens abertas da loja para quem vai contar.
func (s *Service) ContagensAbertas(ctx context.Context, lojaID string) ([]ContagemAberta, error) {
	if err := perms.Require(ctx, permContagemContar+"|"+permContagemVer); err != nil {
		return nil, err
	}
	out := []ContagemAberta{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := lojaDe(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colsAberta+` FROM contagens c JOIN lojas l ON l.id = c.loja_id WHERE c.loja_id = $1 AND c.status = 'aberta' ORDER BY c.iniciada_em DESC`, loja)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContagemAberta, error) { return scanAberta(r) })
		return err
	})
	return out, err
}

func contagemAberta(ctx context.Context, tx pgx.Tx, id uuid.UUID, travar bool) (ContagemAberta, string, error) {
	var status string
	var c ContagemAberta
	q := `SELECT ` + colsAberta + `, c.status FROM contagens c JOIN lojas l ON l.id = c.loja_id WHERE c.id = $1`
	if travar {
		q += ` FOR UPDATE OF c`
	}
	err := tx.QueryRow(ctx, q, id).
		Scan(&c.ID, &c.Numero, &c.LojaID, &c.LojaNome, &c.Nome, &c.Area, &c.IniciadaEm, &status)
	if err == pgx.ErrNoRows {
		return c, "", apperr.NotFound("Contagem")
	}
	if err != nil {
		return c, "", err
	}
	return c, status, perms.RequireLoja(ctx, tx, c.LojaID)
}

// ProdutosParaContar acha o produto pelo código lido (código de barras, código ou de uma embalagem) ou pelo nome. Nunca traz saldo.
// Produto com variações devolve as variações (quem conta escolhe qual).
func (s *Service) ProdutosParaContar(ctx context.Context, contagemID uuid.UUID, codigo, q string) ([]ContagemProduto, error) {
	if err := perms.Require(ctx, permContagemContar); err != nil {
		return nil, err
	}
	out := []ContagemProduto{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, _, err := contagemAberta(ctx, tx, contagemID, false); err != nil {
			return err
		}
		texto := strings.TrimSpace(codigo)
		if texto == "" {
			texto = strings.TrimSpace(q)
		}
		if texto == "" {
			return nil
		}
		cond := `(i.codigo = $1 OR i.codigo_barras = $1 OR EXISTS
			(SELECT 1 FROM item_embalagens e WHERE e.item_id = i.id AND e.codigo_barras = $1))`
		args := []any{texto}
		if strings.TrimSpace(codigo) == "" {
			cond, args = itens.FiltroBusca("i", texto, itens.BuscaTodas, args)
		}
		const folha = sqlContavel
		rows, err := tx.Query(ctx, `SELECT i.id, i.nome, coalesce(i.variacao, ''), i.codigo, coalesce(i.codigo_barras, ''), coalesce(u.sigla, ''), app_localizacao_estoque(i.id), i.possui_variacoes
			FROM itens i LEFT JOIN unidades u ON u.id = i.unidade_id
			WHERE `+folha+` AND `+cond+` ORDER BY (i.codigo_barras = $1 OR i.codigo = $1) DESC, i.nome, i.variacao LIMIT 30`, args...)
		if err != nil {
			return err
		}
		type achado struct {
			p   ContagemProduto
			pai bool
		}
		achados, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (achado, error) {
			var a achado
			return a, r.Scan(&a.p.ItemID, &a.p.Nome, &a.p.Variacao, &a.p.Codigo, &a.p.CodigoBarras, &a.p.Unidade, &a.p.Localizacao, &a.pai)
		})
		if err != nil {
			return err
		}
		vistos := map[uuid.UUID]bool{}
		for _, a := range achados {
			ps := []ContagemProduto{a.p}
			if a.pai { // produto com variações não tem saldo próprio: quem conta escolhe a variação
				rs, err := tx.Query(ctx, `SELECT i.id, i.nome, coalesce(i.variacao, ''), i.codigo, coalesce(i.codigo_barras, ''), coalesce(u.sigla, ''), app_localizacao_estoque(i.id)
					FROM itens i LEFT JOIN unidades u ON u.id = i.unidade_id WHERE i.pai_id = $1 AND `+folha+` ORDER BY i.variacao`, a.p.ItemID)
				if err != nil {
					return err
				}
				ps, err = pgx.CollectRows(rs, func(r pgx.CollectableRow) (ContagemProduto, error) {
					var p ContagemProduto
					return p, r.Scan(&p.ItemID, &p.Nome, &p.Variacao, &p.Codigo, &p.CodigoBarras, &p.Unidade, &p.Localizacao)
				})
				if err != nil {
					return err
				}
			}
			for _, p := range ps {
				if vistos[p.ItemID] {
					continue
				}
				vistos[p.ItemID] = true
				p.Fator = "1"
				// o código de uma embalagem (caixa, fardo) conta em caixas: o aparelho multiplica pelo fator
				var sigla string
				var fator decimal.Decimal
				if err := tx.QueryRow(ctx, `SELECT sigla, fator FROM item_embalagens WHERE item_id = $1 AND codigo_barras = $2`, p.ItemID, texto).Scan(&sigla, &fator); err == nil {
					p.Fator, p.EmbalagemSigla = fator.Round(4).String(), sigla
				} else if err != pgx.ErrNoRows {
					return err
				}
				out = append(out, p)
			}
		}
		return fotosDeContar(ctx, tx, out)
	})
	return out, err
}

// fotosDeContar põe a foto em quem conta: não é saldo nem valor, então não fura a conferência cega.
func fotosDeContar(ctx context.Context, tx pgx.Tx, ps []ContagemProduto) error {
	return anexo.PreencherFotos(ctx, tx, ps, func(p *ContagemProduto) (uuid.UUID, **uuid.UUID) { return p.ItemID, &p.FotoID })
}

// RegistrarLeitura guarda a contagem de um produto. Idempotente pela chave: o envio repetido (fila do aparelho sem sinal) devolve a mesma leitura.
// A hora do bip vem do aparelho e é corrigida pela diferença entre o relógio dele e o do servidor; nunca fica no futuro nem antes da contagem.
func (s *Service) RegistrarLeitura(ctx context.Context, contagemID uuid.UUID, in ContagemLeituraInput) (ContagemLeitura, error) {
	if err := perms.Require(ctx, permContagemContar); err != nil {
		return ContagemLeitura{}, err
	}
	var out ContagemLeitura
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Serializa a gravação com o fechamento, o cancelamento e a aprovação.
		ca, status, err := contagemAberta(ctx, tx, contagemID, true)
		if err != nil {
			return err
		}
		chave := strings.TrimSpace(in.Chave)
		if chave == "" || len([]rune(chave)) > 80 {
			return apperr.Invalid(map[string]string{"chave": "Informe uma chave de leitura de até 80 caracteres."})
		}
		// repetição de um envio que já chegou: responde igual, mesmo que a contagem tenha fechado nesse meio-tempo
		if l, ok, err := leituraPorChave(ctx, tx, contagemID, chave); err != nil {
			return err
		} else if ok {
			out = l
			return nil
		}
		if status != "aberta" {
			return apperr.Conflict("Esta contagem já foi fechada. Solicite à gerência a abertura de outra.")
		}
		f := apperr.Fields{}
		qtd := dec(f, "quantidade", in.Quantidade)
		if qtd.IsNegative() {
			f.Add("quantidade", "A quantidade não pode ser negativa.")
		}
		if qtd.GreaterThan(decimal.NewFromInt(1_000_000)) {
			f.Add("quantidade", "Quantidade grande demais: confira o número.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		modo := in.Modo
		if modo == "" {
			modo = "somar"
		}
		if modo != "somar" && modo != "substituir" {
			return apperr.Invalid(map[string]string{"modo": "Escolha somar ou substituir."})
		}
		var nome string
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT i.nome || CASE WHEN coalesce(i.variacao, '') <> '' THEN ' ' || i.variacao ELSE '' END,
			`+sqlFolhaContavel+` FROM itens i WHERE i.id = $1`, in.ItemID).Scan(&nome, &ok); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.Invalid(map[string]string{"item_id": "Produto não encontrado."})
			}
			return err
		}
		if !ok {
			return apperr.Invalid(map[string]string{"item_id": "Este produto não entra na contagem (serviço, kit, sem controle de estoque ou com variações: escolha a variação)."})
		}
		agora := time.Now()
		lida := agora
		if in.LidaEm != nil {
			lida = *in.LidaEm
			if in.EnviadoEm != nil { // relógio do aparelho adiantado ou atrasado: usa a mesma diferença do envio
				lida = lida.Add(agora.Sub(*in.EnviadoEm))
			}
		}
		if lida.After(agora) {
			lida = agora
		}
		if lida.Before(ca.IniciadaEm) {
			lida = ca.IniciadaEm
		}
		p := authctx.Atual(ctx)
		id := uuid.Must(uuid.NewV7())
		tag, err := tx.Exec(ctx, `INSERT INTO contagem_leituras (id, contagem_id, item_id, quantidade, modo, lida_em, contador_id, contador_nome, chave)
			VALUES ($1, $2, $3, $4::numeric, $5, $6, $7, $8, $9) ON CONFLICT (contagem_id, chave) DO NOTHING`, id, contagemID, in.ItemID, qtd.String(), modo, lida, p.AtorID(), p.Nome, chave)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 { // dois envios da mesma chave ao mesmo tempo: o outro ganhou
			l, _, err := leituraPorChave(ctx, tx, contagemID, chave)
			out = l
			return err
		}
		// Mesmo uma leitura que mantém o total pode mudar o instante usado para a compensação.
		if _, err := tx.Exec(ctx, `UPDATE contagem_itens SET aprovado_em = NULL, aprovado_por = NULL,
			aprovado_por_nome = '', aprovado_contado = NULL WHERE contagem_id = $1 AND item_id = $2 AND aprovado_em IS NOT NULL`, contagemID, in.ItemID); err != nil {
			return err
		}
		out = ContagemLeitura{ID: id, ItemID: in.ItemID, Nome: nome, Quantidade: qtdStr(qtd), Modo: modo, LidaEm: lida}
		return nil
	})
	return out, err
}

// MinhasLeituras é o histórico de quem conta (as leituras dele, o total dele por produto) e a lista de recontagem. Sem saldo.
func (s *Service) MinhasLeituras(ctx context.Context, contagemID uuid.UUID) (ContagemMinhas, error) {
	if err := perms.Require(ctx, permContagemContar); err != nil {
		return ContagemMinhas{}, err
	}
	var out ContagemMinhas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ca, _, err := contagemAberta(ctx, tx, contagemID, false)
		if err != nil {
			return err
		}
		out.Contagem = ca
		out.Leituras = []ContagemMinhaLeitura{}
		out.Contados = []uuid.UUID{}
		out.Recontar = []ContagemProduto{}
		out.Rodada = []ContagemProduto{}
		p := authctx.Atual(ctx)
		rows, err := tx.Query(ctx, `SELECT l.id, l.item_id, i.nome || CASE WHEN coalesce(i.variacao, '') <> '' THEN ' ' || i.variacao ELSE '' END, l.quantidade, l.modo, l.lida_em
			FROM contagem_leituras l JOIN itens i ON i.id = l.item_id
			LEFT JOIN contagem_itens ci ON ci.contagem_id = l.contagem_id AND ci.item_id = l.item_id
			WHERE l.contagem_id = $1 AND l.contador_id = $2 AND (ci.recontar_desde IS NULL OR l.lida_em >= ci.recontar_desde) ORDER BY l.lida_em DESC, l.id DESC LIMIT 200`, contagemID, p.AtorID())
		if err != nil {
			return err
		}
		out.Leituras, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContagemMinhaLeitura, error) {
			var l ContagemMinhaLeitura
			var q decimal.Decimal
			if err := r.Scan(&l.ID, &l.ItemID, &l.Nome, &q, &l.Modo, &l.LidaEm); err != nil {
				return l, err
			}
			l.Quantidade = qtdStr(q)
			return l, nil
		})
		if err != nil {
			return err
		}
		ls, err := leiturasDaContagem(ctx, tx, contagemID)
		if err != nil {
			return err
		}
		meu := map[uuid.UUID]decimal.Decimal{}
		mine := ls[:0:0]
		for _, l := range ls {
			if l.contado != nil && *l.contado == p.AtorID() {
				mine = append(mine, l)
			}
		}
		decs, err := decisoesDaContagem(ctx, tx, contagemID)
		if err != nil {
			return err
		}
		recontar := map[uuid.UUID]time.Time{}
		for id, d := range decs {
			if d.recontar != nil {
				recontar[id] = *d.recontar
			}
		}
		for item, c := range consolidar(mine, recontar) {
			meu[item] = c.total
			out.Contados = append(out.Contados, item)
		}
		// ordem fixa: a tela consulta de novo a cada 30 s e a lista não muda de ordem sozinha
		slices.SortFunc(out.Contados, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
		for i := range out.Leituras {
			out.Leituras[i].MeuTotal = qtdStr(meu[out.Leituras[i].ItemID])
		}
		rs, err := tx.Query(ctx, `SELECT i.id, i.nome, coalesce(i.variacao, ''), i.codigo, coalesce(i.codigo_barras, ''), coalesce(u.sigla, ''), app_localizacao_estoque(i.id)
			FROM contagem_itens ci JOIN itens i ON i.id = ci.item_id LEFT JOIN unidades u ON u.id = i.unidade_id WHERE ci.contagem_id = $1 AND ci.recontar_desde IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM contagem_leituras l WHERE l.contagem_id = ci.contagem_id AND l.item_id = ci.item_id AND l.lida_em >= ci.recontar_desde) ORDER BY i.nome`, contagemID)
		if err != nil {
			return err
		}
		out.Recontar, err = pgx.CollectRows(rs, func(r pgx.CollectableRow) (ContagemProduto, error) {
			var c ContagemProduto
			c.Fator = "1"
			return c, r.Scan(&c.ItemID, &c.Nome, &c.Variacao, &c.Codigo, &c.CodigoBarras, &c.Unidade, &c.Localizacao)
		})
		if err != nil {
			return err
		}
		if out.Rodada, err = rodadaPorContar(ctx, tx, contagemID); err != nil {
			return err
		}
		if err := anexo.PreencherFotos(ctx, tx, out.Leituras, func(l *ContagemMinhaLeitura) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID }); err != nil {
			return err
		}
		if err := fotosDeContar(ctx, tx, out.Recontar); err != nil {
			return err
		}
		return fotosDeContar(ctx, tx, out.Rodada)
	})
	return out, err
}

// leituraPorChave devolve a leitura já gravada com a chave (envio repetido do aparelho).
func leituraPorChave(ctx context.Context, tx pgx.Tx, contagemID uuid.UUID, chave string) (ContagemLeitura, bool, error) {
	var l ContagemLeitura
	var q decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT l.id, l.item_id, l.quantidade, l.modo, l.lida_em, i.nome || CASE WHEN coalesce(i.variacao, '') <> '' THEN ' ' || i.variacao ELSE '' END
		FROM contagem_leituras l JOIN itens i ON i.id = l.item_id WHERE l.contagem_id = $1 AND l.chave = $2`, contagemID, chave).Scan(&l.ID, &l.ItemID, &q, &l.Modo, &l.LidaEm, &l.Nome)
	if err == pgx.ErrNoRows {
		return l, false, nil
	}
	if err != nil {
		return l, false, err
	}
	l.Quantidade, l.Repetida = qtdStr(q), true
	return l, true, nil
}
