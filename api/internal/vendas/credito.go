package vendas

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// Crédito pré-autorizado no pedido (PERM-16b, Q9). O crédito cobre o desconto acima do limite da pessoa: no pedido (o desconto máximo), no item e
// no teto mensal de desconto, nunca além do teto duro nem do que quem concedeu daria livre. A regra é uma só, aplicada sempre ao pedido como
// ficou gravado: a reserva é o que ele passa dos limites de quem tem o crédito menos o que um gerente, uma aprovação ou quem tem limite para isso
// já liberou, até onde o crédito cobre. Se o crédito não cobre, o código só é pedido quando o pedido piorou; senão fica o que já estava. Outra
// pessoa libera só o que os limites dela cobrem. A venda cancelada não reserva e, enquanto está cancelada, o liberado só fica ou encolhe (só código
// ou aprovação o aumentam): o resto é acertado na reativação, que segue a mesma regra. Com a chave desligada (ou o módulo fora de «ativo») nada
// é lido.

// chegadaDoCampo marca o orçamento que o app de campo está entregando: o que passa do limite por item (que no orçamento só avisa) já reserva o
// crédito, e não abre pedido de aprovação.
type chegadaDoCampo struct{}

const msgCreditoInsuficiente = "O desconto excede o seu limite e o crédito pré-autorizado. Reduza o desconto ou solicite a liberação do gerente."
const msgCreditoVencido = "O crédito pré-autorizado usado neste orçamento venceu ou foi revogado, ou quem concedeu não tem mais alçada para esse valor."
const msgPercentualDoConcedente = "O crédito pré-autorizado não cobre este percentual: excede a alçada de quem concedeu."
const msgCreditoNaReativacao = "O crédito pré-autorizado desta venda foi devolvido ao saldo e não a cobre mais. Solicite a liberação do gerente."

// sessaoCredito é o que um pedido pode usar de crédito enquanto é gravado (os créditos ficam travados na transação).
type sessaoCredito struct {
	// titular: de quem é o crédito do pedido (quem o usou primeiro); outro: quem grava não é essa pessoa e não gasta saldo novo dela
	titular     uuid.UUID
	outro       bool
	loja        uuid.UUID
	cliente     *uuid.UUID
	disponiveis []consumo.CreditoDisponivel
	usos        []consumo.UsoPedido
	aceita      map[uuid.UUID]bool
	// guardado: o pedido já tem registro de crédito
	guardado bool
	// liberado: o que já foi liberado neste pedido sem gastar crédito
	liberado consumo.Liberado
	// antes e agora: o que o documento gravado e o que está chegando passam dos limites do titular (antes é nil no documento novo)
	antes *consumo.Excessos
	agora consumo.Excessos
	// passou: alguma checagem só passou por causa do crédito
	passou bool
	// vendido: o documento já era venda; a reserva gasta segura o pedido que não piora, mesmo que o crédito tenha deixado de valer
	vendido bool
	// cresceu: o percentual de desconto do documento aumentou nesta gravação
	cresceu bool
	// reabrindo: volta de um cancelamento; conversao: o orçamento virando venda; aprovado: a aprovação do pedido cobriu
	reabrindo, conversao, aprovado bool
	// livreMes: o livre do teto mensal do titular (nil sem teto); mes: o excesso do mês já gravado, na leitura sem gravação
	livreMes *decimal.Decimal
	mes      decimal.Decimal
	// negado: o desconto do pedido passa do teto do titular (o crédito não o libera)
	negado bool
	// proprio: o desconto do documento cabe no limite de quem grava
	proprio   bool
	flexCobre bool
	// motivo: por que um crédito da pessoa não está servindo
	motivo string
}

// pedidoCredito é o que a conta do crédito olha num documento.
type pedidoCredito struct {
	id, loja    uuid.UUID
	cliente     *uuid.UUID
	bruto, desc decimal.Decimal
	doc         acesso.DocVenda
	// flexCobre: o saldo flex já libera o desconto do pedido
	flexCobre bool
	// antes é o documento gravado, na edição
	antes              *Pedido
	cresceu, conversao bool
}

// comoUsuario põe a pessoa no lugar de quem grava (os limites e o desconto máximo passam a ser os dela).
func comoUsuario(ctx context.Context, quem uuid.UUID) context.Context {
	p := authctx.Atual(ctx)
	p.Tipo, p.UserID, p.LojasDe, p.Beneficiario, p.Delegacao = "usuario", quem, quem, uuid.Nil, nil
	return authctx.With(ctx, p)
}

// comoTitular é o contexto em que o excesso do pedido é medido: os limites de quem tem o crédito.
func (c *sessaoCredito) comoTitular(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (context.Context, error) {
	if !c.outro {
		return ctx, nil
	}
	return acesso.ComLimitesVenda(comoUsuario(ctx, c.titular), tx, loja, chavesDoPedido)
}

// abrirCredito devolve nil quando o crédito não vale aqui (desligado, sem pessoa, sem crédito nem registro) sem consultar mais nada.
func abrirCredito(ctx context.Context, tx pgx.Tx, d pedidoCredito) (*sessaoCredito, error) {
	if !consumo.CreditoPossivel(ctx) {
		return nil, nil
	}
	ligado, err := consumo.CreditoLigado(ctx, tx)
	if err != nil {
		return nil, err
	}
	quemGrava := authctx.Atual(ctx).Beneficiado()
	c := &sessaoCredito{titular: quemGrava, loja: d.loja, cliente: d.cliente, aceita: map[uuid.UUID]bool{},
		vendido: d.antes != nil && d.antes.Etapa == Venda, cresceu: d.cresceu, conversao: d.conversao, flexCobre: d.flexCobre}
	if d.id != uuid.Nil {
		g, err := consumo.CreditoDoPedido(ctx, tx, d.id)
		if err != nil {
			return nil, err
		}
		if g != nil {
			c.titular, c.liberado, c.guardado = g.Vendedor, g.Liberado, true
		}
	}
	c.outro = c.titular != quemGrava
	if err := consumo.TravarCreditos(ctx, tx, d.id, c.titular); err != nil {
		return nil, err
	}
	if d.id != uuid.Nil {
		if c.usos, err = consumo.UsosDoPedido(ctx, tx, d.id, d.cliente, d.loja); err != nil {
			return nil, err
		}
	}
	if !ligado { // desligado depois de usado: as reservas deixam de valer e nada novo é dado
		for i := range c.usos {
			c.usos[i].Valido, c.usos[i].Morto = false, true
		}
	} else if c.titular != uuid.Nil {
		if c.disponiveis, err = consumo.Disponiveis(ctx, tx, c.titular, d.id, d.cliente, d.loja); err != nil {
			return nil, err
		}
	}
	if len(c.disponiveis) == 0 && len(c.usos) == 0 && !c.guardado {
		return nil, nil
	}
	return c, c.medir(ctx, tx, d)
}

// excessoCredito é o que um documento passa dos limites da pessoa do contexto.
type excessoCredito struct {
	pct, pedido, itens decimal.Decimal
	linhas             []acesso.Excesso // as linhas acima do limite por item
	proprio, negado    bool
	livreMes           *decimal.Decimal
}

func medirExcesso(ctx context.Context, tx pgx.Tx, d pedidoCredito) (excessoCredito, error) {
	out := excessoCredito{proprio: true}
	if d.bruto.IsPositive() {
		out.pct = d.desc.Div(d.bruto).Mul(decimal.NewFromInt(100)).Round(2)
	}
	if out.pct.IsPositive() && !d.flexCobre {
		ef, err := descontoEmVigor(ctx, tx, d.loja)
		if err != nil {
			return out, err
		}
		out.proprio = ef.Livre == nil || ef.Classificar(out.pct) == acesso.FaixaLivre
		if ef.Livre != nil && ef.Classificar(out.pct) != acesso.FaixaLivre {
			out.negado = ef.Classificar(out.pct) == acesso.FaixaNegado
			out.pedido = decimal.Max(decimal.Zero, d.desc.Sub(d.bruto.Mul(*ef.Livre).Div(decimal.NewFromInt(100)))).RoundCeil(2)
		}
	}
	lim, err := carregarLimitesDoPedido(ctx, tx, d.loja)
	if err != nil {
		return out, err
	}
	out.itens, out.linhas = lim.ExcedenteDescontoItem(d.doc)
	if lim != nil {
		if n, ok := lim.Numero(acesso.DescontoMensal); ok {
			out.livreMes = n.Livre
		}
	}
	return out, nil
}

// excessosDe junta as linhas do mesmo item.
func excessosDe(e excessoCredito, mes decimal.Decimal) consumo.Excessos {
	out := consumo.Excessos{Pedido: e.pedido, Mes: mes}
	posicao := map[uuid.UUID]int{}
	for _, l := range e.linhas {
		i, ok := posicao[l.Item]
		if !ok {
			i, posicao[l.Item] = len(out.Linhas), len(out.Linhas)
			out.Linhas = append(out.Linhas, consumo.ExcessoItem{Item: l.Item})
		}
		out.Linhas[i].Valor = out.Linhas[i].Valor.Add(l.Acima)
		out.Linhas[i].Pct = decimal.Max(out.Linhas[i].Pct, l.Valor)
	}
	return out
}

// medir calcula o que passa dos limites do titular, confere quem concedeu cada crédito (o desconto em % precisa ser um que essa pessoa daria
// livre) e, sem registro anterior, o que o pedido gravado já passava: isso foi aceito sem crédito e conta como liberado. O cancelado não conta:
// nada nele foi aceito como venda.
func (c *sessaoCredito) medir(ctx context.Context, tx pgx.Tx, d pedidoCredito) error {
	como, err := c.comoTitular(ctx, tx, d.loja)
	if err != nil {
		return err
	}
	e, err := medirExcesso(como, tx, d)
	if err != nil {
		return err
	}
	c.agora, c.proprio, c.livreMes, c.negado = excessosDe(e, decimal.Zero), e.proprio, e.livreMes, e.negado
	if c.outro {
		meu, err := medirExcesso(ctx, tx, d)
		if err != nil {
			return err
		}
		c.proprio = meu.proprio
	}
	var concedentes []uuid.UUID
	for _, x := range c.disponiveis {
		if x.Impedimento != "" {
			c.motivo = x.Impedimento
			continue
		}
		concedentes = append(concedentes, x.Concedeu)
	}
	if err := c.conferirConcedentes(ctx, tx, d.loja, e, concedentes); err != nil {
		return err
	}
	if c.motivo == "" && len(c.aceita) > 0 {
		c.motivo = msgPercentualDoConcedente
		for _, ok := range c.aceita {
			if ok {
				c.motivo = ""
			}
		}
	}
	if d.antes != nil {
		antes, err := pedidoCreditoDe(ctx, tx, *d.antes, dataDoCredito(*d.antes))
		if err != nil {
			return err
		}
		a, err := medirExcesso(como, tx, antes)
		if err != nil {
			return err
		}
		mes := decimal.Zero
		if d.antes.Etapa == Venda {
			if mes, err = c.excessoDoMes(ctx, tx, *d.antes); err != nil {
				return err
			}
		}
		x := excessosDe(a, mes)
		c.antes = &x
	}
	if !c.guardado {
		switch {
		case c.antes != nil:
			if !situacaoCancela(d.antes.Situacao) {
				c.liberado = c.liberado.Liberar(*c.antes, decimal.Zero, c.vendido)
			}
		case c.conversao: // o orçamento que nunca usou crédito teve o desconto do pedido conferido ao salvar
			c.liberado = c.liberado.Liberar(c.agora, decimal.Zero, false)
		}
	}
	return nil
}

// conferirConcedentes marca quem concedeu que daria livre os percentuais deste documento.
func (c *sessaoCredito) conferirConcedentes(ctx context.Context, tx pgx.Tx, loja uuid.UUID, e excessoCredito, quem []uuid.UUID) error {
	pcts := make([]decimal.Decimal, len(e.linhas))
	for i, l := range e.linhas {
		pcts[i] = l.Valor
	}
	for _, q := range quem {
		if _, visto := c.aceita[q]; visto {
			continue
		}
		ok, err := concedentePermite(ctx, tx, q, loja, e.pct, e.pedido.IsPositive(), pcts)
		if err != nil {
			return err
		}
		c.aceita[q] = ok
	}
	return nil
}

// excessoDoMes é o excesso do teto mensal do titular com o desconto do documento (zero sem teto).
func (c *sessaoCredito) excessoDoMes(ctx context.Context, tx pgx.Tx, p Pedido) (decimal.Decimal, error) {
	if c.livreMes == nil {
		return decimal.Zero, nil
	}
	_, desconto := descontoValores(p)
	return consumo.ExcessoDoMes(ctx, tx, p.ID, c.titular, acesso.DescontoMensal, decimal.Max(decimal.Zero, desconto), *c.livreMes)
}

// meus são as reservas ativas de quem tem o crédito.
func (c *sessaoCredito) meus() []consumo.UsoPedido {
	var out []consumo.UsoPedido
	for _, u := range c.usos {
		if u.Ativo && u.Vendedor == c.titular {
			out = append(out, u)
		}
	}
	return out
}

// serve: a reserva é de um crédito que ainda vale para o documento e para o desconto de agora.
func (c *sessaoCredito) serve(u consumo.UsoPedido) bool { return u.Valido && c.aceito(u.Concedeu) }

// gasto: a reserva já saiu do saldo numa venda que continua valendo para este cliente e loja.
func (c *sessaoCredito) gasto(u consumo.UsoPedido) bool { return c.vendido && u.Aqui }

// piorou: o documento passa mais que o gravado (ou é novo, volta de um cancelamento ou mudou para onde a reserva não vale). O orçamento cujo
// crédito deixou de valer só piora quando o percentual aumenta: vender confere de novo.
func (c *sessaoCredito) piorou(e consumo.Excessos) bool {
	if c.antes == nil || c.reabrindo || c.cresceu || slices.ContainsFunc(c.meus(), func(u consumo.UsoPedido) bool { return !u.Aqui }) {
		return true
	}
	antes := map[uuid.UUID]consumo.ExcessoItem{}
	for _, l := range c.antes.Linhas {
		antes[l.Item] = l
	}
	subiu := e.Pedido.GreaterThan(c.antes.Pedido) || e.Mes.GreaterThan(c.antes.Mes) || slices.ContainsFunc(e.Linhas, func(l consumo.ExcessoItem) bool {
		return l.Valor.GreaterThan(antes[l.Item].Valor) || l.Pct.GreaterThan(antes[l.Item].Pct)
	})
	if !c.vendido && slices.ContainsFunc(c.meus(), func(u consumo.UsoPedido) bool { return u.Morto }) {
		return false
	}
	return subiu
}

// complemento acrescenta à recusa o motivo de o crédito não estar servindo.
func (c *sessaoCredito) complemento() string {
	if c == nil || c.motivo == "" {
		return ""
	}
	return " " + c.motivo
}

// concedentePermite: quem concedeu não libera um percentual maior que o que daria livre.
func concedentePermite(ctx context.Context, tx pgx.Tx, quem, loja uuid.UUID, pct decimal.Decimal, noPedido bool, itens []decimal.Decimal) (bool, error) {
	como := comoUsuario(ctx, quem)
	p := authctx.Atual(como)
	if noPedido {
		ef, err := descontoEmVigor(como, tx, loja)
		if err != nil || ef.Classificar(pct) != acesso.FaixaLivre {
			return false, err
		}
	}
	if len(itens) == 0 {
		return true, nil
	}
	lim, err := acesso.CarregarLimites(como, tx, p, loja, []string{acesso.LimiteDescontoItem}, time.Now())
	if err != nil {
		return false, err
	}
	n, ok := lim.Numero(acesso.LimiteDescontoItem)
	if !ok {
		return true, nil
	}
	for _, x := range itens {
		if n.Classificar(x) != acesso.FaixaLivre {
			return false, nil
		}
	}
	return true, nil
}

func (c *sessaoCredito) aceito(quem uuid.UUID) bool { return c.aceita[quem] }

// cobre: o saldo de quem grava (e, no pedido que não piorou, o que a venda já gastou) paga o valor.
func (c *sessaoCredito) cobre(valor decimal.Decimal) bool {
	if c == nil || c.outro && !c.reabrindo || !valor.IsPositive() {
		return false
	}
	total := consumo.SomaDisponivel(c.disponiveis, c.aceito)
	if !c.piorou(c.agora) {
		for _, u := range c.meus() {
			if !c.serve(u) && c.gasto(u) {
				total = total.Add(u.Valor)
			}
		}
	}
	return !total.LessThan(valor)
}

// falta é o que o crédito precisaria cobrir no documento que está chegando, com o excesso do mês informado.
func (c *sessaoCredito) falta(mes decimal.Decimal) decimal.Decimal {
	e := c.agora
	e.Mes = mes
	return c.liberado.Falta(e, true)
}

// partir divide o que falta entre os créditos aceitos, na ordem em que vieram, mantendo o que o pedido já tem em base.
func (c *sessaoCredito) partir(base map[uuid.UUID]decimal.Decimal, falta decimal.Decimal) (map[uuid.UUID]decimal.Decimal, bool) {
	out := maps.Clone(base)
	if out == nil {
		out = map[uuid.UUID]decimal.Decimal{}
	}
	for _, x := range c.disponiveis {
		if !falta.IsPositive() {
			break
		}
		livre := x.Resta.Sub(out[x.ID])
		if !c.aceito(x.Concedeu) || !livre.IsPositive() {
			continue
		}
		v := decimal.Min(livre, falta)
		out[x.ID], falta = out[x.ID].Add(v), falta.Sub(v)
	}
	return out, !falta.IsPositive()
}

// liberaDescontoDoPedido: o desconto do pedido acima do limite passa sem código de gerente porque o crédito paga.
func (c *sessaoCredito) liberaDescontoDoPedido(codigo string) bool {
	if c == nil || codigo != "" || c.negado || !c.agora.Pedido.IsPositive() || !c.cobre(c.falta(decimal.Zero)) {
		return false
	}
	c.passou = true
	return true
}

// tirarItens remove dos excessos o desconto por item que o crédito paga.
func (c *sessaoCredito) tirarItens(excessos []acesso.Excesso) []acesso.Excesso {
	if c == nil || len(c.agora.Linhas) == 0 || !c.cobre(c.falta(decimal.Zero)) {
		return excessos
	}
	out := excessos[:0:0]
	for _, e := range excessos {
		if e.Chave == acesso.LimiteDescontoItem && e.Faixa == acesso.FaixaAprovacao {
			c.passou = true
			continue
		}
		out = append(out, e)
	}
	return out
}

// cobreMes: o excesso do teto mensal de desconto passa porque o crédito paga (ou já foi liberado). Conta o excesso inteiro do pedido, não só o
// que esta gravação acrescentou: o liberado também é o acumulado.
func (c *sessaoCredito) cobreMes(ctx context.Context, tx pgx.Tx, p Pedido, e acesso.Excesso) (bool, error) {
	if c == nil || e.Chave != acesso.DescontoMensal || e.Faixa != acesso.FaixaAprovacao {
		return false, nil
	}
	total, err := c.excessoDoMes(ctx, tx, p)
	if err != nil {
		return false, err
	}
	if v := c.falta(decimal.Max(total, e.Acima)); v.IsPositive() && !c.cobre(v) {
		return false, nil
	}
	c.passou = true
	return true, nil
}

// parteCredito é o que o pedido tem reservado em cada crédito.
type parteCredito struct {
	total  decimal.Decimal
	partes []consumo.UsoPedido
}

// parte junta as reservas que valem; o que já não serve vem primeiro, para que ao diminuir volte o saldo que ainda pode ser usado.
func (c *sessaoCredito) parte(vale func(consumo.UsoPedido) bool) *parteCredito {
	out := &parteCredito{}
	for _, u := range c.meus() {
		if vale(u) {
			out.partes, out.total = append(out.partes, u), out.total.Add(u.Valor)
		}
	}
	slices.SortStableFunc(out.partes, func(a, b consumo.UsoPedido) int {
		switch {
		case c.serve(a) == c.serve(b):
			return 0
		case c.serve(a):
			return 1
		}
		return -1
	})
	return out
}

// encolher mantém os mesmos créditos até o novo total.
func (r *parteCredito) encolher(total decimal.Decimal) map[uuid.UUID]decimal.Decimal {
	out := map[uuid.UUID]decimal.Decimal{}
	for _, u := range r.partes {
		if !total.IsPositive() {
			break
		}
		v := decimal.Min(u.Valor, total)
		out[u.CreditoID], total = v, total.Sub(v)
	}
	return out
}

// fechar grava a reserva do pedido como ele ficou: o que ele passa dos limites do titular (o maior entre o desconto do pedido, o dos itens e o
// teto do mês) menos o liberado, até onde o crédito cobre. Vale para gravar, editar, converter e voltar de um cancelamento; o documento cancelado
// não reserva nada e o liberado dele só cresce com código ou aprovação.
func (c *sessaoCredito) fechar(ctx context.Context, tx pgx.Tx, p Pedido) error {
	_, desconto := descontoValores(p)
	desconto = decimal.Max(decimal.Zero, desconto).RoundCeil(2)
	// o excesso é o do pedido GRAVADO (o enviado pode trazer itens que uma venda travada não troca)
	final, err := pedidoCreditoDe(ctx, tx, p, dataDoCredito(p))
	if err != nil {
		return err
	}
	como, err := c.comoTitular(ctx, tx, p.LojaID)
	if err != nil {
		return err
	}
	e, err := medirExcesso(como, tx, final)
	if err != nil {
		return err
	}
	venda := p.Etapa == Venda
	c.livreMes = e.livreMes
	mes := decimal.Zero
	if venda {
		if mes, err = c.excessoDoMes(ctx, tx, p); err != nil {
			return err
		}
	}
	m := excessosDe(e, mes)
	cancelada := situacaoCancela(p.Situacao)
	if c.flexCobre && !cancelada { // o saldo flex libera o desconto do pedido
		c.liberado.Pedido = decimal.Max(c.liberado.Pedido, m.Pedido)
	}
	// obrigatorio: o que só o crédito (ou o gerente) libera; desejado: com o que no orçamento apenas avisa
	comItens := venda || c.guardado || ctx.Value(chegadaDoCampo{}) != nil
	obrigatorio := decimal.Min(c.liberado.Falta(m, venda), desconto)
	desejado := decimal.Min(c.liberado.Falta(m, comItens), desconto)
	// a venda sem registro que é cancelada guarda o que já tinha sido aceito: depois de cancelada isso não se deduz mais do documento
	if !c.guardado && !c.passou && desejado.IsZero() && (!cancelada || c.liberado.Nada()) {
		return nil
	}
	gerente, _ := ctx.Value(chaveGerente{}).(codigoConferido)
	autoridade := gerente.ok || c.aprovado
	if cancelada { // nada é reservado (o cancelamento devolveu); o que não foi liberado por quem pode é acertado na reativação
		if autoridade {
			c.liberado = c.liberado.Liberar(m, decimal.Zero, venda)
		}
		c.liberado = c.liberado.Limitar(m)
		return consumo.GravarCreditoDoPedido(ctx, tx, p.ID, consumo.PedidoComCredito{Vendedor: c.titular, Liberado: c.liberado})
	}
	piorou := c.piorou(m)
	// outra pessoa: o que os limites dela não cobrem continua sendo do crédito (ou pede o código). Quem reativa toma de novo como o titular.
	editor, outraPessoa := consumo.Excessos{}, c.outro && !c.reabrindo
	if outraPessoa {
		meu, err := medirExcesso(ctx, tx, final)
		if err != nil {
			return err
		}
		if c.flexCobre {
			meu.pedido = decimal.Zero
		}
		editor = excessosDe(meu, decimal.Zero) // o teto mensal dela é conferido no consumo
	}
	doEditor := func(comItens bool) decimal.Decimal { return consumo.Liberado{}.Falta(editor, comItens) }

	var partes map[uuid.UUID]decimal.Decimal
	cobriu := false
	if !autoridade {
		base := c.parte(func(u consumo.UsoPedido) bool { return c.serve(u) || c.gasto(u) && !piorou })
		for i, v := range []decimal.Decimal{desejado, obrigatorio} {
			if outraPessoa {
				v = decimal.Min(v, decimal.Max(base.total, doEditor(i == 0 && comItens || venda)))
			}
			if !v.GreaterThan(base.total) {
				partes, cobriu = base.encolher(v), true
			} else {
				partes, cobriu = c.partir(base.encolher(base.total), v.Sub(base.total))
			}
			if cobriu {
				break
			}
		}
		if !cobriu && piorou && (!c.conversao || c.outro) {
			msg := msgCreditoInsuficiente + c.complemento()
			if c.reabrindo {
				msg = msgCreditoNaReativacao
			}
			return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": msg})
		}
	}
	if !cobriu { // fica o que já está lá, nunca além do que o pedido passa
		fica := c.parte(func(u consumo.UsoPedido) bool { return u.Aqui })
		if autoridade || c.conversao {
			fica = c.parte(func(u consumo.UsoPedido) bool { return c.serve(u) || c.gasto(u) })
		}
		partes = fica.encolher(decimal.Min(desejado, fica.total))
	}
	coberto := decimal.Zero
	for _, v := range partes {
		coberto = coberto.Add(v)
	}
	if autoridade || c.conversao || c.outro && piorou { // o que o crédito não cobriu foi liberado por quem pode
		c.liberado = c.liberado.Liberar(m, coberto, venda)
	}
	c.liberado = c.liberado.Limitar(m)
	if err := consumo.GravarUsos(ctx, tx, p.ID, c.titular, partes); err != nil {
		return err
	}
	// o crédito que voltou ao saldo deixa de contar como liberado no teto do mês
	if devolvido := c.parte(func(consumo.UsoPedido) bool { return true }).total.Sub(coberto); venda && devolvido.IsPositive() {
		if err := consumo.DevolverLiberacaoDoConsumo(ctx, tx, p.ID, acesso.DescontoMensal, devolvido, coberto.Add(c.liberado.Mes)); err != nil {
			return err
		}
	}
	// o que um código ou uma aprovação liberou numa venda fica registrado mesmo sem gastar crédito, para valer depois de um cancelamento
	if !c.guardado && !coberto.IsPositive() && !(autoridade && venda && !c.liberado.Nada()) {
		return nil
	}
	return consumo.GravarCreditoDoPedido(ctx, tx, p.ID, consumo.PedidoComCredito{Vendedor: c.titular, Liberado: c.liberado})
}

// dataDoCredito é a data com que se mede o documento gravado: a da venda, ou hoje no orçamento.
func dataDoCredito(p Pedido) string {
	if p.Etapa == Venda && p.DataVenda != "" {
		return p.DataVenda
	}
	return br.Hoje()
}

// pedidoCreditoDe monta a conta do crédito de um pedido gravado (conversão e aprovação).
func pedidoCreditoDe(ctx context.Context, tx pgx.Tx, p Pedido, data string) (pedidoCredito, error) {
	doc, err := docDoPedido(ctx, tx, p, data)
	if err != nil {
		return pedidoCredito{}, err
	}
	bruto, desc := descontoValores(p)
	return pedidoCredito{id: p.ID, loja: p.LojaID, cliente: p.ClienteID, bruto: bruto, desc: desc, doc: doc}, nil
}

// creditoDaReabertura abre o crédito do pedido que volta de um cancelamento (nil no que nunca usou crédito).
func creditoDaReabertura(ctx context.Context, tx pgx.Tx, p Pedido) (*sessaoCredito, error) {
	if !consumo.CreditoPossivel(ctx) {
		return nil, nil
	}
	if g, err := consumo.CreditoDoPedido(ctx, tx, p.ID); err != nil || g == nil {
		return nil, err
	}
	d, err := pedidoCreditoDe(ctx, tx, p, dataDoCredito(p))
	if err != nil {
		return nil, err
	}
	d.antes = &p
	c, err := abrirCredito(ctx, tx, d)
	if c != nil {
		c.reabrindo = true
	}
	return c, err
}

// creditoDaConversao abre o crédito do orçamento que vira venda (nil sem crédito nem registro).
func creditoDaConversao(ctx context.Context, tx pgx.Tx, p Pedido) (*sessaoCredito, error) {
	if !consumo.CreditoPossivel(ctx) || foraDosLimites(ctx, p.Importado) {
		return nil, nil
	}
	d, err := pedidoCreditoDe(ctx, tx, p, br.Hoje())
	if err != nil {
		return nil, err
	}
	d.conversao = true
	return abrirCredito(ctx, tx, d)
}

// naConversao tira dos excessos o que a reserva válida do pedido já paga (o desconto por item e o teto do mês) e acrescenta o do desconto do
// pedido que ela não paga. Só lê.
func (c *sessaoCredito) naConversao(excessos []acesso.Excesso, desconto decimal.Decimal) []acesso.Excesso {
	if c == nil {
		return excessos
	}
	pago, vencido := decimal.Zero, false
	for _, u := range c.meus() {
		if c.serve(u) {
			pago = pago.Add(u.Valor)
		} else {
			vencido = true
		}
	}
	mes := c.mes
	for _, e := range excessos {
		if e.Chave == acesso.DescontoMensal {
			mes = decimal.Max(mes, e.Acima)
		}
	}
	precisa := c.falta(mes)
	out := excessos[:0:0]
	for _, e := range excessos {
		coberto := e.Faixa == acesso.FaixaAprovacao && (e.Chave == acesso.LimiteDescontoItem || e.Chave == acesso.DescontoMensal) &&
			precisa.IsPositive() && !pago.LessThan(precisa)
		if !coberto {
			out = append(out, e)
		}
	}
	if c.liberado.Falta(c.agora, false).GreaterThan(pago) && !c.proprio {
		msg := msgCreditoInsuficiente
		if vencido {
			msg = msgCreditoVencido
		}
		out = append(out, acesso.Excesso{Chave: acesso.LimiteDescontoPedido, Linha: -1, Parcela: -1, Campo: "desconto", Faixa: acesso.FaixaAprovacao,
			Valor: desconto, Msg: msg})
	}
	return out
}

// pagosPeloSaldo tira dos excessos o que o saldo de quem converte paga.
func (c *sessaoCredito) pagosPeloSaldo(ctx context.Context, tx pgx.Tx, p Pedido, excessos []acesso.Excesso) ([]acesso.Excesso, error) {
	if c == nil {
		return excessos, nil
	}
	out := excessos[:0:0]
	for _, e := range c.tirarItens(excessos) {
		switch {
		case e.Chave == acesso.LimiteDescontoPedido && e.Faixa == acesso.FaixaAprovacao && c.cobre(c.falta(decimal.Zero)):
			c.passou = true
		default:
			coberto, err := c.cobreMes(ctx, tx, p, e)
			if err != nil {
				return nil, err
			}
			if !coberto {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// fecharConversao grava a reserva da venda depois que a conversão passou. cancelada é a situação de destino.
func (c *sessaoCredito) fecharConversao(ctx context.Context, tx pgx.Tx, p Pedido, cancelada bool) error {
	if c == nil {
		return nil
	}
	// o orçamento ainda está na situação dele; vale a de destino da venda
	p.Etapa, p.Situacao.Cancela = Venda, cancelada
	return c.fechar(ctx, tx, p)
}

// semOsPagosPeloCredito tira dos excessos o que a reserva válida do pedido já paga (só lê): é o que a aprovação do pedido e a troca de situação
// consultam.
func semOsPagosPeloCredito(ctx context.Context, tx pgx.Tx, p Pedido, excessos []acesso.Excesso) ([]acesso.Excesso, error) {
	if !consumo.CreditoPossivel(ctx) {
		return excessos, nil
	}
	g, err := consumo.CreditoDoPedido(ctx, tx, p.ID)
	if err != nil || g == nil {
		return excessos, err
	}
	c := &sessaoCredito{titular: g.Vendedor, outro: g.Vendedor != authctx.Atual(ctx).Beneficiado(), liberado: g.Liberado, guardado: true, aceita: map[uuid.UUID]bool{}}
	if c.usos, err = consumo.UsosDoPedido(ctx, tx, p.ID, p.ClienteID, p.LojaID); err != nil {
		return nil, err
	}
	ligado, err := consumo.CreditoLigado(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i := range c.usos {
		c.usos[i].Valido = c.usos[i].Valido && ligado
	}
	d, err := pedidoCreditoDe(ctx, tx, p, br.Hoje())
	if err != nil {
		return nil, err
	}
	como, err := c.comoTitular(ctx, tx, p.LojaID)
	if err != nil {
		return nil, err
	}
	e, err := medirExcesso(como, tx, d)
	if err != nil {
		return nil, err
	}
	c.agora, c.proprio, c.livreMes = excessosDe(e, decimal.Zero), e.proprio, e.livreMes
	if c.outro {
		meu, err := medirExcesso(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		c.proprio = meu.proprio
	}
	var concedentes []uuid.UUID
	for _, u := range c.usos {
		concedentes = append(concedentes, u.Concedeu)
	}
	if err := c.conferirConcedentes(ctx, tx, p.LojaID, e, concedentes); err != nil {
		return nil, err
	}
	if p.Etapa == Venda {
		if c.mes, err = c.excessoDoMes(ctx, tx, p); err != nil {
			return nil, err
		}
	}
	_, desconto := descontoValores(p)
	return c.naConversao(excessos, desconto), nil
}
