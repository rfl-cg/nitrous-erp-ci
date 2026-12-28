// Package pontos é o livro-razão da fidelidade (FID-01): ganho, resgate, estorno e expiração de pontos por cliente.
// O saldo é sempre a soma do livro (tabela imutável). Vendas, devoluções e a rotina diária de eventos usam as mesmas funções;
// quem gasta pontos (o resgate vira vale-compra) fica no pacote fidelidade.
package pontos

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/livro"
)

// Livro é o descritor do livro de pontos para o núcleo comum (LIV-01): trava por cliente e saldo como soma de fidelidade_movimentos.
// Sem período: os pontos têm a própria validade (expira_em), tratada por SQLAVencer.
var Livro = livro.Novo(livro.Livro{Dominio: "fidelidade", Tabela: "fidelidade_movimentos", ColDono: "cliente_id", ColValor: "pontos"})

// Config é a regra de uma loja. Sem linha gravada, vale o padrão (desligado: 1 ponto por R$ 1, 100 pontos = R$ 5, 12 meses).
type Config struct {
	LojaID        uuid.UUID
	Ativo         bool
	PontosPorReal decimal.Decimal
	PontosResgate int
	ValorResgate  decimal.Decimal
	ValidadeMeses int // 0 = não vence
	AvisarDias    int
	AtivoDesde    *time.Time // quando o programa foi ligado pela última vez; nil = nunca ligado
}

func Padrao(loja uuid.UUID) Config {
	return Config{LojaID: loja, PontosPorReal: decimal.NewFromInt(1), PontosResgate: 100, ValorResgate: decimal.NewFromInt(5), ValidadeMeses: 12, AvisarDias: 30}
}

func LerConfig(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (Config, error) {
	c := Padrao(loja)
	err := tx.QueryRow(ctx, `SELECT ativo, pontos_por_real, pontos_resgate, valor_resgate, validade_meses, avisar_dias, ativo_desde FROM fidelidade_config WHERE loja_id = $1`, loja).
		Scan(&c.Ativo, &c.PontosPorReal, &c.PontosResgate, &c.ValorResgate, &c.ValidadeMeses, &c.AvisarDias, &c.AtivoDesde)
	if err == pgx.ErrNoRows {
		return c, nil
	}
	return c, err
}

// Travar serializa as operações de pontos de um cliente (como o crédito do OE-29b): dois resgates ao mesmo tempo esperam um pelo outro.
func Travar(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) error {
	return Livro.Travar(ctx, tx, cliente)
}

// Saldo é a soma do livro. Pode ficar negativo: a devolução de uma venda cujos pontos já foram gastos tira o que o cliente não tem mais
// (o saldo negativo bloqueia novos resgates até o cliente ganhar de volta).
func Saldo(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) (int, error) {
	s, err := Livro.Saldo(ctx, tx, cliente)
	return int(s.IntPart()), err
}

// Lancamento acrescenta uma linha ao livro. A conferência de saldo é de quem chama, com o cliente travado.
type Lancamento struct {
	LojaID, ClienteID uuid.UUID
	Tipo, Motivo      string
	Pontos            int
	Base              *decimal.Decimal
	ExpiraEm          *time.Time
	PedidoID          *uuid.UUID
	Ciclo             *int
	DevolucaoID       *uuid.UUID
	ValeID            *uuid.UUID
	GanhoID           *uuid.UUID
	Dia               *time.Time
	Observacao        string
	Ator              string
}

func Lancar(ctx context.Context, tx pgx.Tx, l Lancamento) (uuid.UUID, error) {
	var obs, ator *string
	if l.Observacao != "" {
		obs = &l.Observacao
	}
	if l.Ator != "" {
		ator = &l.Ator
	}
	id := uuid.Must(uuid.NewV7())
	_, err := tx.Exec(ctx, `INSERT INTO fidelidade_movimentos (id, loja_id, cliente_id, tipo, motivo, pontos, base_valor, expira_em, pedido_id, ciclo, devolucao_id, vale_id, ganho_id, dia, observacao, ator_nome)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
		id, l.LojaID, l.ClienteID, l.Tipo, l.Motivo, l.Pontos, l.Base, l.ExpiraEm, l.PedidoID, l.Ciclo, l.DevolucaoID, l.ValeID, l.GanhoID, l.Dia, obs, ator)
	return id, err
}

// Disponivel é o saldo que o cliente pode gastar hoje: sem os pontos já vencidos que a rotina diária ainda não lançou.
func Disponivel(ctx context.Context, tx pgx.Tx, cliente uuid.UUID, hoje time.Time) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT coalesce(sum(pontos), 0)::int - `+SQLAVencer("$1::uuid", "$2::date - 1")+`::int FROM fidelidade_movimentos WHERE cliente_id = $1`, cliente, hoje).Scan(&n)
	return n, err
}

// Venda é o que o módulo de Vendas informa quando a venda passa a valer ou deixa de valer.
type Venda struct {
	PedidoID  uuid.UUID
	LojaID    uuid.UUID
	ClienteID *uuid.UUID
	Numero    int64
	Data      string // AAAA-MM-DD
	Total     decimal.Decimal
	Frete     decimal.Decimal
	Ator      string
}

// SincronizarVenda é chamada junto do financeiro da venda. Quando a venda vale (deve): lança os pontos uma vez por ciclo e, se a
// venda confirmada for editada, lança a diferença. Quando deixa de valer (cancelada, excluída): estorna o que ainda restava.
// Sem cliente, não há pontos. Toda leitura do livro acontece depois de travar o cliente.
//
// Base dos pontos = total da venda − frete − parte paga com vale-compra (o vale já foi crédito; o frete não é mercadoria).
// Arredondamento: pontos = ⌊base × pontos por real⌋ (sempre para baixo); estorno proporcional = arredondado ao inteiro mais próximo,
// e a última devolução fecha o que sobrou.
func SincronizarVenda(ctx context.Context, tx pgx.Tx, v Venda, deve bool) error {
	if v.ClienteID == nil {
		return nil
	}
	if deve {
		return ganharVenda(ctx, tx, v)
	}
	return estornarCancelamento(ctx, tx, v)
}

// cicloVenda é o estado dos pontos de uma venda no ciclo mais recente.
type cicloVenda struct {
	ganhoID    uuid.UUID
	cliente    uuid.UUID
	loja       uuid.UUID
	ciclo      int
	expira     *time.Time
	ativo      bool
	pontos     int             // pontos do ciclo: ganho da venda + ajustes (sem devoluções)
	base       decimal.Decimal // base acumulada do ciclo
	devolvidos int             // pontos já estornados por devolução neste ciclo, em positivo
	movido     bool            // os pontos mudaram de cadastro (mesclagem)
	copia      *uuid.UUID      // a cópia do lote da venda no cadastro que hoje tem os pontos
	origem     uuid.UUID       // o cadastro que ganhou os pontos deste ciclo
}

// acompanhar leva o ciclo para o cadastro que hoje tem os pontos dele, já travado.
func (c *cicloVenda) acompanhar(ctx context.Context, tx pgx.Tx) error {
	c.origem = c.cliente
	atual, err := travarAtual(ctx, tx, c.cliente)
	if err != nil {
		return err
	}
	if atual == c.cliente {
		return nil
	}
	c.movido, c.cliente = true, atual
	c.copia, err = copiaDoLote(ctx, tx, c.ganhoID, atual)
	return err
}

// lote é o ganho_id do estorno: o lote da venda ou, mudando de cadastro, a cópia dele. Sem cópia (o lote não tinha mais nada na
// mesclagem), nenhum: o estorno consome os que vencem primeiro, como sem mesclar.
func (c *cicloVenda) lote() *uuid.UUID {
	if c.movido {
		return c.copia
	}
	return &c.ganhoID
}

func cicloAtual(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (*cicloVenda, error) {
	var c cicloVenda
	err := tx.QueryRow(ctx, `SELECT g.id, g.cliente_id, g.loja_id, g.ciclo, g.expira_em,
			NOT EXISTS (SELECT 1 FROM fidelidade_movimentos x WHERE x.pedido_id = g.pedido_id AND x.ciclo = g.ciclo AND x.motivo = 'cancelamento'),
			coalesce(sum(a.pontos) FILTER (WHERE a.motivo IN ('venda','ajuste')), 0)::int,
			coalesce(sum(a.base_valor) FILTER (WHERE a.motivo IN ('venda','ajuste')), 0),
			coalesce(-sum(a.pontos) FILTER (WHERE a.motivo = 'devolucao'), 0)::int
		FROM fidelidade_movimentos g
		JOIN fidelidade_movimentos a ON a.pedido_id = g.pedido_id AND a.ciclo = g.ciclo
		WHERE g.pedido_id = $1 AND g.tipo = 'ganho' AND g.motivo = 'venda'
		GROUP BY g.id ORDER BY g.ciclo DESC LIMIT 1`, pedido).
		Scan(&c.ganhoID, &c.cliente, &c.loja, &c.ciclo, &c.expira, &c.ativo, &c.pontos, &c.base, &c.devolvidos)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &c, err
}

// vendaPontua diz se a data da venda (AAAA-MM-DD; vazia = hoje) é de depois de o programa ser ligado: só a venda a partir do dia
// em que o programa foi ligado (Brasília) rende pontos. Vale também para a venda antiga reeditada depois.
func (c Config) vendaPontua(data string) bool {
	if c.AtivoDesde == nil {
		return true
	}
	if data == "" {
		data = br.Hoje()
	}
	return data >= br.DataEm(*c.AtivoDesde)
}

// estornar lança o estorno (l.Pontos zero ou negativo) no lote da venda. Se o cadastro passou por mesclagem e o estorno é maior do que
// o que sobrava no lote, o que passou é redistribuído entre os lotes do mesmo cadastro de origem (redistribuir).
func (c *cicloVenda) estornar(ctx context.Context, tx pgx.Tx, l Lancamento) error {
	l.GanhoID = c.lote()
	quanto := -l.Pontos
	var antes int
	var acertado bool
	if l.GanhoID != nil && quanto > 0 {
		if err := tx.QueryRow(ctx, `SELECT l.rest, l.acerto FROM (`+SQLLotes("$1::uuid")+`) l WHERE l.id = $2`, c.cliente, *l.GanhoID).Scan(&antes, &acertado); err != nil {
			return err
		}
	}
	if _, err := Lancar(ctx, tx, l); err != nil || quanto <= 0 {
		return err
	}
	passou := 0
	switch {
	case l.GanhoID == nil: // o lote da venda não tinha mais nada quando o cadastro foi mesclado
		passou = quanto
	case acertado:
		passou = max(quanto-antes, 0) - max(-antes, 0)
	}
	if passou <= 0 {
		return nil
	}
	return redistribuir(ctx, tx, c.cliente, c.origem, passou, l)
}

func (c *cicloVenda) vencido(hoje time.Time) bool {
	return c.expira != nil && c.expira.Before(hoje)
}

var agora = time.Now

// ComRelogio troca o «agora» dos lançamentos de pontos e devolve o que desfaz a troca (só para testes).
func ComRelogio(f func() time.Time) (desfazer func()) {
	antes := agora
	agora = f
	return func() { agora = antes }
}

func hoje() time.Time {
	return br.DiaEmBrasilia(agora())
}

func baseDaVenda(ctx context.Context, tx pgx.Tx, v Venda) (decimal.Decimal, error) {
	var vale decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0) FROM pedido_parcelas WHERE pedido_id = $1 AND vale_id IS NOT NULL`, v.PedidoID).Scan(&vale); err != nil {
		return decimal.Zero, err
	}
	return decimal.Max(v.Total.Sub(v.Frete).Sub(vale), decimal.Zero).Round(2), nil
}

func ganharVenda(ctx context.Context, tx pgx.Tx, v Venda) error {
	cfg, err := LerConfig(ctx, tx, v.LojaID)
	if err != nil || !cfg.Ativo {
		return err
	}
	cliente, err := travarAtual(ctx, tx, *v.ClienteID)
	if err != nil {
		return err
	}
	v.ClienteID = &cliente
	c, err := cicloAtual(ctx, tx, v.PedidoID) // já com o cliente travado
	if err != nil {
		return err
	}
	// venda que mudou de cliente (ou de cadastro, na mesclagem): o ajuste cai no livro de quem tem os pontos, que também é travado
	if c != nil {
		if err := c.acompanhar(ctx, tx); err != nil {
			return err
		}
	}
	base, err := baseDaVenda(ctx, tx, v)
	if err != nil {
		return err
	}
	if c != nil && c.ativo {
		return ajustarVenda(ctx, tx, v, cfg, c, base)
	}
	if !cfg.vendaPontua(v.Data) {
		return nil // venda de antes de ligar o programa não rende pontos, nem reeditada depois
	}
	ciclo := 1
	if c != nil {
		ciclo = c.ciclo + 1
	}
	pts := int(base.Mul(cfg.PontosPorReal).Floor().IntPart())
	if pts <= 0 {
		return nil
	}
	exp := expiraEm(cfg, v.Data)
	if exp != nil && exp.Before(hoje()) {
		return nil // venda antiga (do tempo em que o programa estava desligado) reeditada: os pontos já nasceriam vencidos
	}
	_, err = Lancar(ctx, tx, Lancamento{LojaID: v.LojaID, ClienteID: *v.ClienteID, Tipo: "ganho", Motivo: "venda", Pontos: pts, Base: &base, ExpiraEm: exp, PedidoID: &v.PedidoID, Ciclo: &ciclo,
		Observacao: fmt.Sprintf("Venda nº %d", v.Numero), Ator: v.Ator})
	return err
}

func expiraEm(cfg Config, data string) *time.Time {
	if cfg.ValidadeMeses <= 0 {
		return nil
	}
	d, okData := br.DataISO(data)
	if !okData {
		d = hoje()
	}
	x := d.AddDate(0, cfg.ValidadeMeses, 0)
	return &x
}

// ajustarVenda: venda confirmada que foi editada. A base mudou? Lança a diferença de pontos (ganho extra ou estorno de ajuste),
// no mesmo lote e com a mesma validade da venda. Sem mudança de base, nada acontece.
func ajustarVenda(ctx context.Context, tx pgx.Tx, v Venda, cfg Config, c *cicloVenda, base decimal.Decimal) error {
	if base.Equal(c.base) {
		return nil
	}
	delta := livro.DiferencaInt(int(base.Mul(cfg.PontosPorReal).Floor().IntPart()), c.pontos)
	dBase := base.Sub(c.base)
	obs := fmt.Sprintf("Venda nº %d editada", v.Numero)
	l := Lancamento{LojaID: c.loja, ClienteID: c.cliente, Pontos: delta, Base: &dBase, PedidoID: &v.PedidoID, Ciclo: &c.ciclo, Observacao: obs, Ator: v.Ator, Motivo: "ajuste"}
	switch {
	case delta > 0:
		l.Tipo, l.ExpiraEm = "ganho", c.expira
	case delta < 0:
		l.Tipo = "estorno"
		if c.vencido(hoje()) {
			l.Pontos = 0 // os pontos do lote já venceram: só registra a nova base
		}
		return c.estornar(ctx, tx, l)
	default:
		l.Tipo, l.Pontos = "estorno", 0 // a base mudou sem mudar os pontos: registra a nova base
	}
	_, err := Lancar(ctx, tx, l)
	return err
}

// TemPontos diz se a venda já rendeu algum ponto (alguma linha no livro). Programa desligado e venda sem pontos: nada a estornar, e o
// caminho quente do cancelamento e da devolução não toma trava nem lê o ciclo (regra 11). Uma venda só rende pontos dentro da sua própria
// transação (que já serializa o pedido), então a leitura sem trava não perde um ganho concorrente.
func TemPontos(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fidelidade_movimentos WHERE pedido_id = $1)`, pedido).Scan(&ok)
	return ok, err
}

func estornarCancelamento(ctx context.Context, tx pgx.Tx, v Venda) error {
	if ok, err := TemPontos(ctx, tx, v.PedidoID); err != nil || !ok {
		return err
	}
	if _, err := travarAtual(ctx, tx, *v.ClienteID); err != nil {
		return err
	}
	c, err := cicloAtual(ctx, tx, v.PedidoID)
	if err != nil || c == nil || !c.ativo {
		return err
	}
	// a venda trocou de cliente depois de pontuar, ou o cadastro foi mesclado: os pontos saem de quem os tem
	if err := c.acompanhar(ctx, tx); err != nil {
		return err
	}
	devolver := max(c.pontos-c.devolvidos, 0)
	if c.vencido(hoje()) {
		devolver = 0
	}
	// a linha entra mesmo com zero ponto: é a marca de que o cancelamento foi tratado (reativar a venda abre um novo ciclo)
	return c.estornar(ctx, tx, Lancamento{LojaID: c.loja, ClienteID: c.cliente, Tipo: "estorno", Motivo: "cancelamento", Pontos: -devolver, PedidoID: &v.PedidoID, Ciclo: &c.ciclo,
		Observacao: fmt.Sprintf("Venda nº %d cancelada", v.Numero), Ator: v.Ator})
}

// EstornarDevolucao tira os pontos na proporção do que foi devolvido: devolvido acumulado da venda ÷ total da venda. A última
// devolução fecha o que sobrou (sem resto de arredondamento). Idempotente por devolução. Se o cliente já gastou esses pontos, o
// saldo fica negativo (decisão M2): o estorno é do que a venda rendeu, não do que sobrou.
func EstornarDevolucao(ctx context.Context, tx pgx.Tx, pedido, devolucao uuid.UUID, cliente *uuid.UUID, totalVenda, devolvidoAcumulado decimal.Decimal, numero int64, ator string) error {
	if cliente == nil || !totalVenda.IsPositive() {
		return nil
	}
	if ok, err := TemPontos(ctx, tx, pedido); err != nil || !ok {
		return err
	}
	if _, err := travarAtual(ctx, tx, *cliente); err != nil {
		return err
	}
	c, err := cicloAtual(ctx, tx, pedido)
	if err != nil || c == nil || !c.ativo {
		return err
	}
	if err := c.acompanhar(ctx, tx); err != nil {
		return err
	}
	alvo := c.pontos
	if devolvidoAcumulado.LessThan(totalVenda) {
		alvo = int(decimal.NewFromInt(int64(c.pontos)).Mul(devolvidoAcumulado).Div(totalVenda).Round(0).IntPart())
	}
	devolver := livro.DiferencaInt(alvo, c.devolvidos)
	if devolver <= 0 || c.vencido(hoje()) {
		return err // pontos do lote vencido já saíram do saldo pela expiração
	}
	return c.estornar(ctx, tx, Lancamento{LojaID: c.loja, ClienteID: c.cliente, Tipo: "estorno", Motivo: "devolucao", Pontos: -devolver, PedidoID: &pedido, Ciclo: &c.ciclo, DevolucaoID: &devolucao,
		Observacao: fmt.Sprintf("Devolução da venda nº %d", numero), Ator: ator})
}

// ReverterResgate devolve os pontos de um resgate cujo vale-compra foi cancelado sem uso. Os pontos voltam como um lote novo, com a
// validade da loja a partir de hoje. Idempotente por vale. Não faz nada se o vale não nasceu de um resgate.
func ReverterResgate(ctx context.Context, tx pgx.Tx, vale uuid.UUID, ator string) error {
	var cliente, loja uuid.UUID
	var pts int
	err := tx.QueryRow(ctx, `SELECT cliente_id, loja_id, -pontos FROM fidelidade_movimentos WHERE vale_id = $1 AND tipo = 'resgate'`, vale).Scan(&cliente, &loja, &pts)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	cliente, err = travarAtual(ctx, tx, cliente) // o vale de um cadastro mesclado devolve os pontos ao que ficou
	if err != nil {
		return err
	}
	var feito bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fidelidade_movimentos WHERE vale_id = $1 AND motivo = 'resgate_cancelado')`, vale).Scan(&feito); err != nil || feito {
		return err // já devolvido
	}
	cfg, err := LerConfig(ctx, tx, loja)
	if err != nil {
		return err
	}
	_, err = Lancar(ctx, tx, Lancamento{LojaID: loja, ClienteID: cliente, Tipo: "ganho", Motivo: "resgate_cancelado", Pontos: pts, ValeID: &vale, ExpiraEm: expiraEm(cfg, br.Hoje()),
		Observacao: "Vale de fidelidade cancelado: os pontos foram devolvidos", Ator: ator})
	return err
}

// Expirar lança a expiração dos pontos vencidos até o dia (exclusive). Idempotente por cliente e dia. Devolve quantos clientes
// tiveram pontos expirados (no máximo limite).
func Expirar(ctx context.Context, tx pgx.Tx, dia string, limite int) (int, error) {
	d, err := br.DataISOComErro(dia)
	if err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `SELECT c.cliente_id FROM (SELECT DISTINCT cliente_id FROM fidelidade_movimentos WHERE tipo = 'ganho' AND expira_em < $1) c
		WHERE `+SQLAVencer("c.cliente_id", "$1::date - 1")+` > 0 ORDER BY c.cliente_id LIMIT $2`, d, limite)
	if err != nil {
		return 0, err
	}
	clientes, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	for _, c := range clientes {
		if err := Travar(ctx, tx, c); err != nil {
			return 0, err
		}
		// recalcula já com o cliente travado
		var expirar int
		var loja uuid.UUID
		err := tx.QueryRow(ctx, `SELECT `+SQLAVencer("$1::uuid", "$2::date - 1")+`::int,
			(SELECT loja_id FROM fidelidade_movimentos WHERE cliente_id = $1 AND tipo = 'ganho' AND expira_em < $2 ORDER BY expira_em LIMIT 1)`, c, d).Scan(&expirar, &loja)
		if err != nil {
			return 0, err
		}
		if expirar <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fidelidade_movimentos (id, loja_id, cliente_id, tipo, motivo, pontos, dia, observacao, ator_nome)
			VALUES ($1, $2, $3, 'expiracao', 'expiracao', $4, $5, 'Pontos vencidos', 'Rotina diária') ON CONFLICT DO NOTHING`, uuid.Must(uuid.NewV7()), loja, c, -expirar, d); err != nil {
			return 0, err
		}
	}
	return len(clientes), nil
}
