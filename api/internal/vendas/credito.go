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
	"nitrous/api/internal/platform/ordem"
)

// Crédito pré-autorizado no pedido (PERM-16b, Q9). O crédito cobre o desconto acima do limite da pessoa: no pedido (o desconto máximo), no item e
// no teto mensal de desconto, nunca além do teto duro nem do que quem concedeu daria livre. Cada checagem que passa graças ao crédito reserva a
// parte no próprio pedido; o que sobra continua pedindo aprovação como hoje. Com a chave desligada (ou o módulo fora de «ativo») nada é lido.

// chegadaDoCampo marca o orçamento que o app de campo está entregando: o que passa do limite por item (que no orçamento só avisa) já reserva o
// crédito, e não abre pedido de aprovação.
type chegadaDoCampo struct{}

const msgCreditoInsuficiente = "O desconto passa do seu limite e do crédito pré-autorizado. Diminua o desconto ou peça a liberação do gerente."
const msgCreditoVencido = "O crédito pré-autorizado usado neste orçamento venceu ou foi revogado, ou quem concedeu já não aprova esse valor."
const msgPercentualDoConcedente = "O crédito pré-autorizado não cobre este percentual: passa do que quem concedeu libera."

// sessaoCredito é o que um pedido pode usar de crédito enquanto é gravado (os créditos ficam travados na transação).
type sessaoCredito struct {
	titular     uuid.UUID
	loja        uuid.UUID
	cliente     *uuid.UUID
	disponiveis []consumo.CreditoDisponivel
	usos        []consumo.UsoPedido
	aceita      map[uuid.UUID]bool
	// quanto do desconto passa do limite: no pedido, nos itens e no teto do mês (este só a venda conhece)
	pedido, itens, mes decimal.Decimal
	// passou: alguma checagem só passou por causa do crédito
	passou bool
	// vendido: o documento já era venda; a reserva gasta fica, mesmo que o crédito tenha deixado de valer
	vendido bool
	// cresceu: o percentual de desconto do documento aumentou nesta gravação
	cresceu bool
	// antesPrecisa: o que a venda gravada passava do limite antes desta edição
	antesPrecisa decimal.Decimal
	// gasto: o que a venda já gastou de créditos que não entram mais no saldo (vencidos, revogados, suspensos)
	gasto decimal.Decimal
	// proprio: o desconto do documento cabe no limite de quem grava
	proprio   bool
	flexCobre bool
	// mesAtivo: a pessoa tem teto mensal de desconto
	mesAtivo bool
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
	antes   *Pedido
	cresceu bool
}

// abrirCredito devolve nil quando o crédito não vale aqui (desligado, sem pessoa, sem crédito nem reserva) sem consultar mais nada.
func abrirCredito(ctx context.Context, tx pgx.Tx, d pedidoCredito) (*sessaoCredito, error) {
	if !consumo.CreditoPossivel(ctx) {
		return nil, nil
	}
	ligado, err := consumo.CreditoLigado(ctx, tx)
	if err != nil {
		return nil, err
	}
	c := &sessaoCredito{titular: authctx.Atual(ctx).Beneficiado(), loja: d.loja, cliente: d.cliente, aceita: map[uuid.UUID]bool{},
		vendido: d.antes != nil && d.antes.Etapa == Venda, cresceu: d.cresceu, flexCobre: d.flexCobre}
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
	if len(c.disponiveis) == 0 && len(c.usos) == 0 {
		return nil, nil
	}
	return c, c.medir(ctx, tx, d)
}

// excesso é o que um documento passa dos limites de quem grava.
type excessoCredito struct {
	pct, pedido, itens decimal.Decimal
	pcts               []decimal.Decimal
	proprio, mesAtivo  bool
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
		if ef.Livre != nil && ef.Classificar(out.pct) == acesso.FaixaAprovacao {
			out.pedido = decimal.Max(decimal.Zero, d.desc.Sub(d.bruto.Mul(*ef.Livre).Div(decimal.NewFromInt(100)))).RoundCeil(2)
		}
	}
	lim, err := carregarLimitesDoPedido(ctx, tx, d.loja)
	if err != nil {
		return out, err
	}
	out.itens, out.pcts = lim.ExcedenteDescontoItem(d.doc)
	if lim != nil {
		n, ok := lim.Numero(acesso.DescontoMensal)
		out.mesAtivo = ok && n.Livre != nil
	}
	return out, nil
}

// medir calcula o que passa do limite, confere quem concedeu cada crédito (o desconto em % precisa ser um que essa pessoa daria livre) e, na
// venda já gravada, o quanto ela passava antes e o que já gastou.
func (c *sessaoCredito) medir(ctx context.Context, tx pgx.Tx, d pedidoCredito) error {
	e, err := medirExcesso(ctx, tx, d)
	if err != nil {
		return err
	}
	c.pedido, c.itens, c.proprio, c.mesAtivo = e.pedido, e.itens, e.proprio, e.mesAtivo
	for _, x := range c.disponiveis {
		if x.Impedimento != "" {
			c.motivo = x.Impedimento
			continue
		}
		if _, visto := c.aceita[x.Concedeu]; visto {
			continue
		}
		ok, err := concedentePermite(ctx, tx, x.Concedeu, d.loja, e.pct, c.pedido.IsPositive(), e.pcts)
		if err != nil {
			return err
		}
		c.aceita[x.Concedeu] = ok
	}
	if c.motivo == "" && len(c.aceita) > 0 {
		c.motivo = msgPercentualDoConcedente
		for _, ok := range c.aceita {
			if ok {
				c.motivo = ""
			}
		}
	}
	if !c.vendido {
		return nil
	}
	for _, u := range c.usos {
		if u.Ativo && u.Vendedor == c.titular && !c.serve(u) {
			c.gasto = c.gasto.Add(u.Valor)
		}
	}
	antes, err := pedidoCreditoDe(ctx, tx, *d.antes, dataDoCredito(*d.antes))
	if err != nil {
		return err
	}
	a, err := medirExcesso(ctx, tx, antes)
	if err != nil {
		return err
	}
	mes := decimal.Zero
	if c.mesAtivo {
		if mes, err = consumo.ExtraDoPedido(ctx, tx, d.id, acesso.DescontoMensal); err != nil {
			return err
		}
	}
	c.antesPrecisa = decimal.Min(decimal.Max(a.pedido, a.itens, mes), antes.desc.RoundCeil(2))
	return nil
}

// serve: a reserva é de um crédito que ainda vale para o documento e para o desconto de agora.
func (c *sessaoCredito) serve(u consumo.UsoPedido) bool { return u.Valido && c.aceito(u.Concedeu) }

// complemento acrescenta à recusa o motivo de o crédito não estar servindo.
func (c *sessaoCredito) complemento() string {
	if c == nil || c.motivo == "" {
		return ""
	}
	return " " + c.motivo
}

// concedentePermite: quem concedeu não libera um percentual maior que o que daria livre.
func concedentePermite(ctx context.Context, tx pgx.Tx, quem, loja uuid.UUID, pct decimal.Decimal, noPedido bool, itens []decimal.Decimal) (bool, error) {
	p := authctx.Atual(ctx)
	p.Tipo, p.UserID, p.LojasDe, p.Beneficiario, p.Delegacao = "usuario", quem, quem, uuid.Nil, nil
	como := authctx.With(ctx, p)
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

// cobre: o saldo dos créditos aceitos (mais o que a venda já gastou) paga o valor.
func (c *sessaoCredito) cobre(valor decimal.Decimal) bool {
	return c != nil && valor.IsPositive() && !consumo.SomaDisponivel(c.disponiveis, c.aceito).Add(c.gasto).LessThan(valor)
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
	if c == nil || codigo != "" || !c.cobre(decimal.Max(c.pedido, c.itens)) || !c.pedido.IsPositive() {
		return false
	}
	c.passou = true
	return true
}

// tirarItens remove dos excessos o desconto por item que o crédito paga.
func (c *sessaoCredito) tirarItens(excessos []acesso.Excesso) []acesso.Excesso {
	if c == nil || !c.cobre(decimal.Max(c.pedido, c.itens)) || !c.itens.IsPositive() {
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

// cobreMes: o excesso do teto mensal de desconto passa porque o crédito paga.
func (c *sessaoCredito) cobreMes(e acesso.Excesso) bool {
	if c == nil || e.Chave != acesso.DescontoMensal || e.Faixa != acesso.FaixaAprovacao || !c.cobre(decimal.Max(e.Acima, decimal.Max(c.pedido, c.itens))) {
		return false
	}
	c.mes, c.passou = e.Acima, true
	return true
}

// parteCredito é o que um pedido tem de uma pessoa: o total, o desconto de quando reservou e as partes.
type parteCredito struct {
	total, desconto decimal.Decimal
	partes          []consumo.UsoPedido
}

func reservasPorPessoa(usos []consumo.UsoPedido, soValidas bool) map[uuid.UUID]*parteCredito {
	out := map[uuid.UUID]*parteCredito{}
	for _, u := range usos {
		if !u.Ativo || soValidas && !u.Valido {
			continue
		}
		r := out[u.Vendedor]
		if r == nil {
			r = &parteCredito{}
			out[u.Vendedor] = r
		}
		r.total = r.total.Add(u.Valor)
		r.desconto = decimal.Max(r.desconto, u.Desconto)
		r.partes = append(r.partes, u)
	}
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

// fechar grava a reserva do pedido salvo: na própria reserva, o que o estado final passa do limite (o maior entre o desconto do pedido, o dos
// itens e o teto do mês), nunca além do crédito. Sem crédito usado nem reserva anterior, não faz nada. Quem não é o dono da reserva só a diminui.
func (c *sessaoCredito) fechar(ctx context.Context, tx pgx.Tx, p Pedido) error {
	_, desconto := descontoValores(p)
	desconto = decimal.Max(decimal.Zero, desconto).RoundCeil(2)
	anteriores := reservasPorPessoa(c.usos, !c.vendido)
	delete(anteriores, c.titular)
	for quem, r := range anteriores { // de outra pessoa: só diminui, com o desconto
		if err := consumo.GravarUsos(ctx, tx, p.ID, quem, r.encolher(decimal.Min(r.menosOQueSaiu(desconto), desconto)), desconto); err != nil {
			return err
		}
	}
	tinha := slices.ContainsFunc(c.usos, func(u consumo.UsoPedido) bool { return u.Ativo && u.Vendedor == c.titular })
	if !tinha && !c.passou {
		return nil
	}
	// o que o pedido GRAVADO passa do limite (o enviado pode trazer itens que uma venda travada não troca)
	final, err := pedidoCreditoDe(ctx, tx, p, dataDoCredito(p))
	if err != nil {
		return err
	}
	final.flexCobre = c.flexCobre
	e, err := medirExcesso(ctx, tx, final)
	if err != nil {
		return err
	}
	c.pedido, c.itens = e.pedido, e.itens
	mes := decimal.Zero
	if p.Etapa == Venda && e.mesAtivo {
		if mes, err = consumo.ExtraDoPedido(ctx, tx, p.ID, acesso.DescontoMensal); err != nil {
			return err
		}
	}
	// obrigatorio: o que só o crédito (ou o gerente) libera; desejado: com o que no orçamento apenas avisa
	obrigatorio := c.pedido
	if p.Etapa == Venda {
		obrigatorio = decimal.Max(obrigatorio, c.itens, mes)
	}
	desejado := obrigatorio
	if tinha || ctx.Value(chegadaDoCampo{}) != nil {
		desejado = decimal.Max(desejado, c.itens)
	}
	obrigatorio, desejado = decimal.Min(obrigatorio, desconto), decimal.Min(desejado, desconto)

	// o que pode ficar da reserva sem nova conferência: na venda, tudo (já gasto); no orçamento, só o que ainda serve. O que já não serve vem
	// primeiro, para que ao diminuir volte o saldo que ainda pode ser usado.
	base := &parteCredito{}
	for _, u := range c.usos {
		if u.Ativo && u.Vendedor == c.titular && (c.vendido || c.serve(u)) {
			base.partes, base.total = append(base.partes, u), base.total.Add(u.Valor)
		}
	}
	slices.SortStableFunc(base.partes, func(a, b consumo.UsoPedido) int {
		switch {
		case c.serve(a) == c.serve(b):
			return 0
		case c.serve(a):
			return 1
		}
		return -1
	})
	grava := func(partes map[uuid.UUID]decimal.Decimal) error {
		return consumo.GravarUsos(ctx, tx, p.ID, c.titular, partes, desconto)
	}
	if gerente, _ := ctx.Value(chaveGerente{}).(codigoConferido); gerente.ok { // o código libera: nada novo sai do crédito
		return grava(base.encolher(decimal.Min(desejado, base.total)))
	}
	for _, valor := range []decimal.Decimal{desejado, obrigatorio} {
		if !valor.GreaterThan(base.total) {
			return grava(base.encolher(valor))
		}
		if partes, ok := c.partir(base.encolher(base.total), valor.Sub(base.total)); ok {
			return grava(partes)
		}
	}
	// orçamento cujo crédito deixou de valer, sem aumentar o desconto: grava como está; vender pede a aprovação
	if p.Etapa == Orcamento && !c.cresceu && slices.ContainsFunc(c.usos, func(u consumo.UsoPedido) bool { return u.Ativo && u.Morto && u.Vendedor == c.titular }) {
		return nil
	}
	// venda que já passava do limite e não piorou (parte liberada por gerente ou aprovação): a reserva não cresce nem pede o código de novo
	if c.vendido && !obrigatorio.GreaterThan(c.antesPrecisa) {
		return grava(base.encolher(decimal.Min(obrigatorio, base.total)))
	}
	return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": msgCreditoInsuficiente + c.complemento()})
}

// dataDoCredito é a data com que se mede o documento gravado: a da venda, ou hoje no orçamento.
func dataDoCredito(p Pedido) string {
	if p.Etapa == Venda && p.DataVenda != "" {
		return p.DataVenda
	}
	return br.Hoje()
}

// menosOQueSaiu é a reserva depois de o desconto do pedido diminuir.
func (r *parteCredito) menosOQueSaiu(desconto decimal.Decimal) decimal.Decimal {
	return decimal.Max(decimal.Zero, r.total.Sub(decimal.Max(decimal.Zero, r.desconto.Sub(desconto))))
}

// creditoNaSituacao trata o cancelamento (o saldo volta) e a volta de uma venda cancelada (o crédito é tomado de novo; sem saldo, pede o gerente).
func creditoNaSituacao(ctx context.Context, tx pgx.Tx, p Pedido) error {
	if situacaoCancela(p.Situacao) {
		return consumo.DevolverCredito(ctx, tx, p.ID)
	}
	if !consumo.CreditoPossivel(ctx) {
		return nil
	}
	ligado, err := consumo.CreditoLigado(ctx, tx)
	if err != nil {
		return err
	}
	if err := consumo.TravarCreditos(ctx, tx, p.ID, uuid.Nil); err != nil {
		return err
	}
	usos, err := consumo.UsosDoPedido(ctx, tx, p.ID, p.ClienteID, p.LojaID)
	if err != nil {
		return err
	}
	parados := map[uuid.UUID]*parteCredito{}
	ativos := reservasPorPessoa(usos, false)
	for _, u := range usos {
		if u.Ativo || ativos[u.Vendedor] != nil {
			continue
		}
		r := parados[u.Vendedor]
		if r == nil {
			r = &parteCredito{}
			parados[u.Vendedor] = r
		}
		r.total, r.desconto = r.total.Add(u.Valor), decimal.Max(r.desconto, u.Desconto)
	}
	gerente, _ := ctx.Value(chaveGerente{}).(codigoConferido)
	for _, quem := range ordem.UUIDs(parados) {
		r := parados[quem]
		c := &sessaoCredito{titular: quem, aceita: map[uuid.UUID]bool{}}
		if ligado {
			if c.disponiveis, err = consumo.Disponiveis(ctx, tx, quem, p.ID, p.ClienteID, p.LojaID); err != nil {
				return err
			}
		}
		for _, x := range c.disponiveis {
			c.aceita[x.Concedeu] = true // o percentual já foi conferido quando a venda usou o crédito
		}
		partes, ok := c.partir(nil, r.total)
		if !ok {
			if !gerente.ok {
				return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": "O crédito pré-autorizado desta venda voltou ao saldo e já não a cobre. Peça a liberação do gerente."})
			}
			continue
		}
		if err := consumo.GravarUsos(ctx, tx, p.ID, quem, partes, r.desconto); err != nil {
			return err
		}
	}
	return nil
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

// cobertosPeloReservado tira dos excessos o que a reserva válida do pedido já paga (o desconto por item e o teto do mês) e acrescenta o aviso de
// reserva que deixou de valer. Só lê.
func (c *sessaoCredito) cobertosPeloReservado(excessos []acesso.Excesso, desconto decimal.Decimal) []acesso.Excesso {
	if c == nil || len(c.usos) == 0 {
		return excessos
	}
	pago, vencido := decimal.Zero, false
	for _, u := range c.usos {
		switch {
		case !u.Ativo:
		case u.Valido:
			pago = pago.Add(u.Valor)
		default:
			vencido = true
		}
	}
	precisa := c.itens
	for _, e := range excessos {
		if e.Chave == acesso.DescontoMensal {
			precisa = decimal.Max(precisa, e.Acima)
		}
	}
	out := excessos[:0:0]
	for _, e := range excessos {
		coberto := e.Faixa == acesso.FaixaAprovacao && (e.Chave == acesso.LimiteDescontoItem || e.Chave == acesso.DescontoMensal) &&
			precisa.IsPositive() && !pago.LessThan(precisa)
		if !coberto {
			out = append(out, e)
		}
	}
	if vencido && !c.proprio && desconto.IsPositive() {
		out = append(out, acesso.Excesso{Chave: acesso.LimiteDescontoPedido, Linha: -1, Parcela: -1, Campo: "desconto", Faixa: acesso.FaixaAprovacao,
			Valor: desconto, Msg: msgCreditoVencido})
	}
	return out
}

// creditoDaConversao abre o crédito do orçamento que vira venda (nil sem crédito nem reserva).
func creditoDaConversao(ctx context.Context, tx pgx.Tx, p Pedido) (*sessaoCredito, error) {
	if !consumo.CreditoPossivel(ctx) || foraDosLimites(ctx, p.Importado) {
		return nil, nil
	}
	d, err := pedidoCreditoDe(ctx, tx, p, br.Hoje())
	if err != nil {
		return nil, err
	}
	return abrirCredito(ctx, tx, d)
}

// naConversao tira o que a reserva do orçamento ou o saldo de quem converte pagam e acrescenta o aviso de reserva vencida.
func (c *sessaoCredito) naConversao(excessos []acesso.Excesso, p Pedido, semCodigo bool) []acesso.Excesso {
	if c == nil {
		return excessos
	}
	_, desconto := descontoValores(p)
	excessos = c.cobertosPeloReservado(excessos, desconto)
	if !semCodigo {
		return excessos
	}
	c.pedido = decimal.Zero // o desconto do pedido foi conferido ao salvar o orçamento
	out := excessos[:0:0]
	for _, e := range c.tirarItens(excessos) {
		if !c.cobreMes(e) {
			out = append(out, e)
		}
	}
	return out
}

// fecharConversao grava a reserva depois que a conversão passou: a vencida sai (o gerente ou a aprovação tomaram o lugar dela) e o que só o saldo
// liberou é reservado agora.
func (c *sessaoCredito) fecharConversao(ctx context.Context, tx pgx.Tx, p Pedido) error {
	if c == nil {
		return nil
	}
	_, desconto := descontoValores(p)
	desconto = decimal.Max(decimal.Zero, desconto).RoundCeil(2)
	validas := reservasPorPessoa(c.usos, true)
	for _, u := range c.usos {
		if u.Ativo && !u.Valido {
			r := validas[u.Vendedor]
			if r == nil {
				r = &parteCredito{}
			}
			if err := consumo.GravarUsos(ctx, tx, p.ID, u.Vendedor, r.encolher(r.total), desconto); err != nil {
				return err
			}
		}
	}
	if !c.passou {
		return nil
	}
	meu := validas[c.titular]
	if meu == nil {
		meu = &parteCredito{}
	}
	valor := decimal.Min(decimal.Max(c.itens, c.mes), desconto)
	if !valor.GreaterThan(meu.total) {
		return nil
	}
	partes, ok := c.partir(meu.encolher(meu.total), valor.Sub(meu.total))
	if !ok {
		return apperr.Conflict("O saldo do crédito pré-autorizado mudou. Tente de novo.")
	}
	return consumo.GravarUsos(ctx, tx, p.ID, c.titular, partes, desconto)
}

// semOsPagosPeloCredito tira dos excessos o que a reserva válida do pedido já paga (só lê): é o que a aprovação do pedido e a volta de uma venda
// cancelada consultam.
func semOsPagosPeloCredito(ctx context.Context, tx pgx.Tx, p Pedido, lim *acesso.LimitesDoDocumento, excessos []acesso.Excesso) ([]acesso.Excesso, error) {
	if !consumo.CreditoPossivel(ctx) {
		return excessos, nil
	}
	usos, err := consumo.UsosDoPedido(ctx, tx, p.ID, p.ClienteID, p.LojaID)
	if err != nil || len(usos) == 0 {
		return excessos, err
	}
	ligado, err := consumo.CreditoLigado(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i := range usos {
		usos[i].Valido = usos[i].Valido && ligado
	}
	c := &sessaoCredito{usos: usos}
	if slices.ContainsFunc(usos, func(u consumo.UsoPedido) bool { return u.Ativo && !u.Valido }) {
		d, err := pedidoCreditoDe(ctx, tx, p, br.Hoje())
		if err != nil {
			return nil, err
		}
		e, err := medirExcesso(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		c.proprio = e.proprio
	}
	if lim != nil {
		d, err := docDoPedido(ctx, tx, p, br.Hoje())
		if err != nil {
			return nil, err
		}
		c.itens, _ = lim.ExcedenteDescontoItem(d)
	}
	_, desconto := descontoValores(p)
	return c.cobertosPeloReservado(excessos, desconto), nil
}
