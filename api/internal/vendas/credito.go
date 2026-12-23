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
const msgCreditoVencido = "O crédito pré-autorizado usado neste orçamento venceu ou foi revogado."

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
}

// pedidoCredito é o que a conta do crédito olha num documento.
type pedidoCredito struct {
	id, loja    uuid.UUID
	cliente     *uuid.UUID
	bruto, desc decimal.Decimal
	doc         acesso.DocVenda
	// flexCobre: o saldo flex já libera o desconto do pedido
	flexCobre bool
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
	c := &sessaoCredito{titular: authctx.Atual(ctx).Beneficiado(), loja: d.loja, cliente: d.cliente, aceita: map[uuid.UUID]bool{}}
	if d.id != uuid.Nil {
		if c.usos, err = consumo.UsosDoPedido(ctx, tx, d.id, d.cliente, d.loja); err != nil {
			return nil, err
		}
	}
	if !ligado { // desligado depois de usado: as reservas deixam de valer e nada novo é dado
		for i := range c.usos {
			c.usos[i].Valido = false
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

// medir calcula o que passa do limite e confere quem concedeu cada crédito: o desconto em % precisa ser um que essa pessoa daria livre.
func (c *sessaoCredito) medir(ctx context.Context, tx pgx.Tx, d pedidoCredito) error {
	pct := decimal.Zero
	if d.bruto.IsPositive() {
		pct = d.desc.Div(d.bruto).Mul(decimal.NewFromInt(100)).Round(2)
	}
	if pct.IsPositive() && !d.flexCobre {
		ef, err := descontoEmVigor(ctx, tx, d.loja)
		if err != nil {
			return err
		}
		if ef.Livre != nil && ef.Classificar(pct) == acesso.FaixaAprovacao {
			c.pedido = decimal.Max(decimal.Zero, d.desc.Sub(d.bruto.Mul(*ef.Livre).Div(decimal.NewFromInt(100)))).RoundCeil(2)
		}
	}
	lim, err := carregarLimitesDoPedido(ctx, tx, d.loja)
	if err != nil {
		return err
	}
	itens, pcts := lim.ExcedenteDescontoItem(d.doc)
	c.itens = itens
	for _, x := range c.disponiveis {
		if _, visto := c.aceita[x.Concedeu]; visto {
			continue
		}
		ok, err := concedentePermite(ctx, tx, x.Concedeu, d.loja, pct, c.pedido.IsPositive(), pcts)
		if err != nil {
			return err
		}
		c.aceita[x.Concedeu] = ok
	}
	return nil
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

// cobre: o saldo dos créditos aceitos paga o valor.
func (c *sessaoCredito) cobre(valor decimal.Decimal) bool {
	return c != nil && valor.IsPositive() && !consumo.SomaDisponivel(c.disponiveis, c.aceito).LessThan(valor)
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

// fechar grava a reserva do pedido salvo. Sem crédito usado nem reserva anterior, não faz nada. Quem não é o dono da reserva só a diminui; o dono
// pode aumentá-la, desde que o saldo pague. vendido: o pedido já era venda (a reserva já gasta não precisa continuar válida para ficar).
func (c *sessaoCredito) fechar(ctx context.Context, tx pgx.Tx, p Pedido, vendido bool) error {
	_, desconto := descontoValores(p)
	desconto = decimal.Max(decimal.Zero, desconto).RoundCeil(2)
	println("DBG fechar", c.titular.String(), len(c.usos), c.passou, vendido, desconto.String(), c.pedido.String(), c.itens.String(), c.mes.String())
	for _, u := range c.usos {
		println("DBG uso", u.Vendedor.String(), u.Valor.String(), u.Desconto.String(), u.Ativo, u.Valido)
	}
	anteriores := reservasPorPessoa(c.usos, !vendido)
	meu := anteriores[c.titular]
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
	if meu == nil {
		meu = &parteCredito{}
	}
	// obrigatorio: o que só o crédito (ou o gerente) libera; desejado: com o que no orçamento apenas avisa
	obrigatorio := c.pedido
	if p.Etapa == Venda {
		obrigatorio = decimal.Max(obrigatorio, c.itens)
	}
	desejado := obrigatorio
	if tinha || ctx.Value(chegadaDoCampo{}) != nil {
		desejado = decimal.Max(desejado, c.itens)
	}
	if vendido && tinha { // venda já reservada: o que saiu do desconto volta; só mede de novo se o desconto cresceu
		fica := meu.menosOQueSaiu(desconto)
		if desconto.GreaterThan(meu.desconto) {
			obrigatorio = decimal.Max(obrigatorio, fica)
		} else {
			obrigatorio = fica
		}
		desejado = obrigatorio
	}
	obrigatorio = decimal.Min(decimal.Max(obrigatorio, c.mes), desconto)
	desejado = decimal.Min(decimal.Max(desejado, c.mes), desconto)
	for _, valor := range []decimal.Decimal{desejado, obrigatorio} {
		if !valor.GreaterThan(meu.total) {
			return consumo.GravarUsos(ctx, tx, p.ID, c.titular, meu.encolher(valor), desconto)
		}
		if partes, ok := c.partir(meu.encolher(meu.total), valor.Sub(meu.total)); ok {
			return consumo.GravarUsos(ctx, tx, p.ID, c.titular, partes, desconto)
		}
	}
	if gerente, _ := ctx.Value(chaveGerente{}).(codigoConferido); !gerente.ok {
		return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": msgCreditoInsuficiente})
	}
	return consumo.GravarUsos(ctx, tx, p.ID, c.titular, meu.encolher(meu.total), desconto)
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
	if vencido && desconto.IsPositive() {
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
