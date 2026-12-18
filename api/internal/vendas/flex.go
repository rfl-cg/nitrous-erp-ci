package vendas

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/flex"
	cadItens "nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// CRM-G11: o saldo flex do vendedor no pedido. Toda a regra do livro mora em internal/flex; aqui só se calcula o que o pedido
// quer que valha (verba do faturado, crédito por vender acima da tabela, consumo pelo desconto além do teto) e se decide quem
// paga o desconto: o saldo do dono do orçamento ou o código de gerente. Desligado (padrão), nada disto muda o pedido.
//
// Regras de quem paga (H3): o teto que vale é o de quem grava (`conferirDesconto`, como sempre); só o dono do orçamento (quem
// lançou o primeiro movimento, ou quem o cria) gasta o saldo dele. Outra pessoa, gerente inclusive, passa do teto só com o
// código de gerente; a devolução de saldo (desconto menor, exclusão, perda, vencimento) sempre vai para o dono original.
// Cresceu o desconto em R$ além do teto do dono (por preço, quantidade ou desconto), cobra-se ou pede-se o código.

var cem = decimal.NewFromInt(100)

// excessoDoTeto é o desconto, em R$, que passa do teto do vendedor (zero: sem teto ou dentro dele).
func excessoDoTeto(teto *decimal.Decimal, bruto, desc decimal.Decimal) decimal.Decimal {
	if teto == nil || !bruto.IsPositive() {
		return decimal.Zero
	}
	e := desc.Sub(teto.Mul(bruto).Div(cem)).Round(2)
	if e.IsNegative() {
		return decimal.Zero
	}
	return e
}

// creditoAcimaTabela é o que a venda passou do preço de referência: o líquido das linhas com referência, já com a parte do
// desconto geral que cabe a elas, menos o que as referências valem. Negativo vira zero (M1).
func creditoAcimaTabela(liquidoRef, totalLinhas, descGeral, valorRef decimal.Decimal) decimal.Decimal {
	if !totalLinhas.IsPositive() {
		return decimal.Zero
	}
	parte := descGeral.Mul(liquidoRef).Div(totalLinhas)
	c := liquidoRef.Sub(parte).Sub(valorRef)
	if c.IsNegative() {
		return decimal.Zero
	}
	return c.Round(2)
}

// flexPlano é o que a gravação do pedido sabe sobre o flex: a avaliação já feita (sob a trava do dono) e o preço de referência
// de cada linha, que vai para pedido_itens.preco_ref.
type flexPlano struct {
	av      flex.Avaliacao
	refs    []*decimal.Decimal
	excesso decimal.Decimal // desconto além do teto do dono, em R$
	cresce  bool            // o excesso passou do que já está pago ou autorizado
	codigo  bool            // veio código de gerente: o gerente autoriza, o saldo não é gasto
	doDono  bool            // quem grava é o dono do saldo
	dono    uuid.UUID
	marcado decimal.Decimal  // excesso TOTAL já autorizado neste pedido (último registro do livro: código de gerente ou saldo que pagou)
	marca   *decimal.Decimal // novo nível da marca a registrar depois de gravar (nil: não muda)
}

// cobre diz se o desconto além do teto já está coberto (pago ou autorizado antes) ou será pago pelo saldo do dono, sem precisar do
// código de gerente.
func (p *flexPlano) cobre() bool {
	return p != nil && !p.codigo && p.excesso.IsPositive() && !p.av.Insuficiente && (p.doDono || !p.cresce)
}

// cobertura é o excesso que já vale: o maior entre o consumo pago e a marca (a marca é o total autorizado, inclusive o que o saldo pagou).
func cobertura(pago, marcado decimal.Decimal) decimal.Decimal { return decimal.Max(pago, marcado) }

func (p *flexPlano) crescimento() bool { return p != nil && p.cresce }

// exigeCodigo: quem não é o dono do saldo não gasta o saldo dele nem usa o teto dele; para aumentar o excesso precisa do código
// de gerente, qualquer que seja o limite de desconto de quem grava.
func (p *flexPlano) exigeCodigo() bool { return p != nil && !p.doDono && p.cresce }

func (p *flexPlano) ref(i int) any {
	if p == nil || i >= len(p.refs) || p.refs[i] == nil {
		return nil
	}
	return p.refs[i].String()
}

// complemento é o fim da mensagem do desconto recusado: diz por que o saldo não pagou.
func (p *flexPlano) complemento() string {
	switch {
	case p == nil || p.codigo || !p.excesso.IsPositive():
		return ""
	case !p.doDono:
		return " O saldo flex é de quem fez o orçamento: outra pessoa precisa do código de gerente."
	case p.av.Insuficiente:
		return fmt.Sprintf(" Seu saldo flex é de %s e o desconto pede mais %s.", br.Reais(p.av.Saldo), br.Reais(p.av.Falta()))
	}
	return ""
}

func (p *flexPlano) efeito() *flex.FlexEfeito {
	if p == nil {
		return nil
	}
	e := p.av.Efeito()
	return &e
}

// donoDoSaldo é quem tem o saldo deste pedido: quem já lançou nele ou, no pedido novo, quem grava. tem diz se o pedido já tem
// histórico no livro (consumo devolvido por perda ou vencimento continua sendo histórico).
func donoDoSaldo(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (dono, eu uuid.UUID, tem bool, err error) {
	if eu, _, err = acesso.FuncionarioDoPrincipal(ctx, tx); err != nil {
		return
	}
	if pedido != uuid.Nil {
		if dono, err = flex.DonoDoPedido(ctx, tx, pedido); err != nil {
			return
		}
	}
	if tem = dono != uuid.Nil; !tem {
		dono = eu
	}
	return
}

func tetoDe(ctx context.Context, tx pgx.Tx, funcionario uuid.UUID) (*decimal.Decimal, error) {
	var max *decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT desconto_max_pct FROM funcionarios WHERE id = $1`, funcionario).Scan(&max)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return max, err
}

// fracaoDevolvida é a parte da venda já devolvida (0 a 1): a verba e o crédito saem na mesma proporção (M2).
func fracaoDevolvida(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, total decimal.Decimal) (decimal.Decimal, error) {
	if pedido == uuid.Nil || !total.IsPositive() {
		return decimal.Zero, nil
	}
	var dev decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0) FROM devolucoes WHERE pedido_id = $1`, pedido).Scan(&dev); err != nil {
		return decimal.Zero, err
	}
	return decimal.Min(decimal.NewFromInt(1), dev.Div(total)), nil
}

// planejarFlex avalia o pedido que está sendo gravado contra o saldo do dono. Devolve nil se o flex está desligado ou ninguém é
// dono (quem grava não tem cadastro de funcionário e o pedido nunca lançou). Não grava nada: aplicar vem depois de o pedido ser
// gravado, na mesma transação. As leituras daqui (pedido antes, config) rodam depois do SELECT ... FOR UPDATE do pedido em
// `gravar`; a trava do vendedor entra na primeira avaliação e dura até o fim da transação.
func planejarFlex(ctx context.Context, tx pgx.Tx, etapa string, situacaoID uuid.UUID, antes *Pedido, in PedidoInput, linhas []linha, rg *regrasDoPedido, loja uuid.UUID,
	semFrete, bruto, descTotal, descGeral decimal.Decimal) (*flexPlano, error) {
	cfg, err := flex.LerConfig(ctx, tx)
	if err != nil || !cfg.Ativo {
		return nil, err
	}
	dono, eu, historico, err := donoDoSaldo(ctx, tx, idDe(antes))
	if err != nil || dono == uuid.Nil {
		return nil, err
	}
	if antes != nil && !historico && etapa == Venda {
		return nil, nil // venda de antes do flex (ou que nunca lançou): quem edita não vira dono do saldo nem ganha a verba dela
	}
	teto, err := tetoDe(ctx, tx, dono)
	if err != nil {
		return nil, err
	}
	p := &flexPlano{refs: make([]*decimal.Decimal, len(linhas)), codigo: strings.TrimSpace(in.CodigoGerente) != "", doDono: eu == dono, dono: dono}
	p.excesso = excessoDoTeto(teto, bruto, descTotal)

	liquidoRef, totalLinhas, valorRef := decimal.Zero, decimal.Zero, decimal.Zero
	for i, l := range linhas {
		totalLinhas = totalLinhas.Add(l.sub)
		if l.emb != nil || i >= len(in.Itens) { // linha de embalagem: sem referência (o preço é o da caixa, não o da unidade)
			continue
		}
		r, err := cadItens.ResolverPrecoTx(ctx, tx, cadItens.ResolverPrecoIn{ItemID: l.itemID, ClienteID: rg.cliente, Quantidade: l.qtd, TabelaID: in.Itens[i].TabelaID, LojaID: &loja, Data: rg.data})
		if err != nil {
			return nil, err
		}
		ref, err := decimal.NewFromString(r.Valor)
		if err != nil || !ref.IsPositive() {
			continue
		}
		p.refs[i] = &ref
		liquidoRef, valorRef = liquidoRef.Add(l.sub), valorRef.Add(ref.Mul(l.qtd))
	}
	sit, _ := obterSituacao(ctx, tx, situacaoID) // situação inválida já é erro de campo mais adiante
	alvo := flex.Alvo{}
	if etapa == Venda && !situacaoCancela(sit) {
		frac, err := fracaoDevolvida(ctx, tx, idDe(antes), semFrete)
		if err != nil {
			return nil, err
		}
		resta := decimal.NewFromInt(1).Sub(frac)
		alvo.Verba = semFrete.Mul(decimal.RequireFromString(cfg.VerbaPct)).Div(cem).Mul(resta)
		if cfg.CreditaAcimaTabela {
			alvo.Credito = creditoAcimaTabela(liquidoRef, totalLinhas, descGeral, valorRef).Mul(resta)
		}
	}
	atual, err := flex.Avaliar(ctx, tx, dono, idDe(antes), alvo)
	if err != nil {
		return nil, err
	}
	pago := atual.Existente.Consumo
	// o que já estava aceito: o consumo pago e, sem histórico no livro, o excesso que já estava gravado (código de gerente de antes)
	if p.marcado, err = flex.ExcessoAutorizado(ctx, tx, idDe(antes)); err != nil {
		return nil, err
	}
	aceito := cobertura(pago, p.marcado)
	if !historico && antes != nil {
		b0, d0 := descontoValores(*antes)
		aceito = decimal.Max(aceito, excessoDoTeto(teto, b0, d0))
	}
	p.cresce = p.excesso.GreaterThan(aceito)
	if p.doDono && !p.codigo && p.cresce {
		// o desconto novo passa do teto: o saldo do dono paga só o que passa do que já vale
		alvo.Consumo = pago.Add(p.excesso.Sub(aceito))
	} else {
		alvo.Consumo = decimal.Min(pago, p.excesso) // sem aumento, ou com código: o consumo só encolhe, nunca cresce
	}
	switch {
	case p.cresce && (p.codigo || p.doDono):
		p.marca = &p.excesso
	case p.excesso.LessThan(p.marcado):
		p.marca = &p.excesso
	}
	if p.av, err = flex.Avaliar(ctx, tx, dono, idDe(antes), alvo); err != nil {
		return nil, err
	}
	return p, nil
}

func idDe(p *Pedido) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return p.ID
}

// aplicar grava no livro o que o pedido (já gravado) muda no saldo.
func (p *flexPlano) aplicar(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, etapa string, numero int64) error {
	if p == nil {
		return nil
	}
	if p.av.Insuficiente {
		return apperr.Conflict("O saldo flex não cobre mais este desconto: confira o saldo e tente de novo.")
	}
	pr := authctx.Atual(ctx)
	nome := nomeEtapa(etapa)
	rotulo := fmt.Sprintf("%s nº %d", texto.Capitalizar(nome), numero)
	if err := flex.Aplicar(ctx, tx, p.av, pedido, rotulo, pr.Nome, pr.AtorID()); err != nil {
		return err
	}
	// a marca é o total autorizado (código de gerente ou saldo que pagou); reduzir o excesso abaixo dela baixa a marca
	if p.marca != nil {
		return flex.MarcarAutorizacao(ctx, tx, p.dono, pedido, *p.marca, rotulo, pr.Nome, pr.AtorID())
	}
	return nil
}

// flexSincronizarVenda refaz, a partir das linhas gravadas, o que a venda lança: verba, crédito acima da tabela (menos a parte
// já devolvida) e, ao gerar a venda de um orçamento, o desconto além do teto que ainda não foi pago. Roda ao gerar a venda, ao
// mudar a situação (cancelar tira verba e crédito, voltar a faturar devolve) e ao registrar uma devolução.
//
// Ao gerar a venda (gerar=true), se o excesso passa do que o orçamento já pagou e o orçamento tem histórico no livro, o saldo do
// dono paga a diferença; sem saldo, ou por outra pessoa, só com o código de gerente (que ainda não foi usado neste pedido).
func flexSincronizarVenda(ctx context.Context, tx pgx.Tx, p Pedido, sit SituacaoPedido, gerar bool, codigo string) error {
	cfg, err := flex.LerConfig(ctx, tx)
	if err != nil || !cfg.Ativo {
		return err
	}
	dono, eu, historico, err := donoDoSaldo(ctx, tx, p.ID)
	if err != nil || dono == uuid.Nil {
		return err
	}
	if !gerar && !historico {
		return nil // venda de antes do flex (ou que nunca lançou): devolução e mudança de situação não inventam um dono
	}
	teto, err := tetoDe(ctx, tx, dono)
	if err != nil {
		return err
	}
	var liquidoRef, totalLinhas, valorRef decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(subtotal), 0), coalesce(sum(subtotal) FILTER (WHERE preco_ref IS NOT NULL), 0),
		coalesce(sum(preco_ref * quantidade), 0) FROM pedido_itens WHERE pedido_id = $1`, p.ID).Scan(&totalLinhas, &liquidoRef, &valorRef); err != nil {
		return err
	}
	total, _ := decimal.NewFromString(p.Total)
	frete, _ := decimal.NewFromString(p.Frete)
	descGeral, _ := decimal.NewFromString(p.DescontoValor)
	alvo := flex.Alvo{}
	if !situacaoCancela(sit) {
		frac, err := fracaoDevolvida(ctx, tx, p.ID, total.Sub(frete))
		if err != nil {
			return err
		}
		resta := decimal.NewFromInt(1).Sub(frac)
		alvo.Verba = total.Sub(frete).Mul(decimal.RequireFromString(cfg.VerbaPct)).Div(cem).Mul(resta)
		if cfg.CreditaAcimaTabela {
			alvo.Credito = creditoAcimaTabela(liquidoRef, totalLinhas, descGeral, valorRef).Mul(resta)
		}
	}
	atual, err := flex.Avaliar(ctx, tx, dono, p.ID, alvo)
	if err != nil {
		return err
	}
	alvo.Consumo = atual.Existente.Consumo
	var marca *decimal.Decimal // novo total autorizado a registrar (código de gerente ou saldo que pagou)
	if gerar && historico {
		bruto, desc := descontoValores(p)
		autorizado, err := flex.ExcessoAutorizado(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		aceito := cobertura(atual.Existente.Consumo, autorizado)
		if excesso := excessoDoTeto(teto, bruto, desc); excesso.GreaterThan(aceito) {
			marca = &excesso
			if strings.TrimSpace(codigo) == "" || !codigoGerenteValido(ctx, codigo) {
				if eu == dono {
					alvo.Consumo = atual.Existente.Consumo.Add(excesso.Sub(aceito))
				}
				cobre, err := flex.Avaliar(ctx, tx, dono, p.ID, alvo)
				if err != nil {
					return err
				}
				if eu != dono || cobre.Insuficiente {
					return apperr.Invalid(map[string]string{"codigo_gerente": fmt.Sprintf("O desconto passa do teto em %s além do que o saldo flex já pagou. Peça o código de gerente.", br.Reais(excesso.Sub(aceito)))})
				}
			}
		}
	}
	av, err := flex.Avaliar(ctx, tx, dono, p.ID, alvo)
	if err != nil {
		return err
	}
	pr := authctx.Atual(ctx)
	rotulo := fmt.Sprintf("Venda nº %d", p.Numero())
	if err := flex.Aplicar(ctx, tx, av, p.ID, rotulo, pr.Nome, pr.AtorID()); err != nil {
		return err
	}
	if marca != nil { // a venda passou pelo código ou pelo saldo: o excesso fica autorizado para as edições seguintes
		return flex.MarcarAutorizacao(ctx, tx, dono, p.ID, *marca, rotulo, pr.Nome, pr.AtorID())
	}
	return nil
}

// flexAoPerder devolve o saldo do orçamento perdido (motivo de perda) e, se a perda sai, cobra de novo o desconto além do teto:
// só quem fez o orçamento reabre com o saldo dele; sem saldo, não reabre. Mês já encerrado não devolve (flex.Congelado).
func flexAoPerder(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, numero int64, perdido bool) error {
	dono, eu, historico, err := donoDoSaldo(ctx, tx, pedido)
	if err != nil || !historico {
		return err
	}
	pr := authctx.Atual(ctx)
	if perdido {
		return flexDevolverEZerarMarca(ctx, tx, dono, pedido, fmt.Sprintf("Orçamento nº %d perdido: saldo devolvido", numero), pr.Nome, pr.AtorID())
	}
	cfg, err := flex.LerConfig(ctx, tx)
	if err != nil || !cfg.Ativo {
		return err
	}
	p, err := obterPedido(ctx, tx, pedido, false)
	if err != nil {
		return err
	}
	teto, err := tetoDe(ctx, tx, dono)
	if err != nil {
		return err
	}
	bruto, desc := descontoValores(p)
	excesso := excessoDoTeto(teto, bruto, desc)
	atual, err := flex.Avaliar(ctx, tx, dono, pedido, flex.Alvo{})
	if err != nil {
		return err
	}
	autorizado, err := flex.ExcessoAutorizado(ctx, tx, pedido)
	if err != nil {
		return err
	}
	aceito := cobertura(atual.Existente.Consumo, autorizado)
	if !excesso.GreaterThan(aceito) {
		return nil
	}
	if eu != dono {
		return apperr.Conflict("Este orçamento tem desconto além do teto de quem o fez e o saldo flex é dele. Peça a essa pessoa para reabri-lo, ou reduza o desconto antes de reabrir.")
	}
	av, err := flex.Avaliar(ctx, tx, dono, pedido, flex.Alvo{Verba: atual.Existente.Verba, Credito: atual.Existente.Credito, Consumo: atual.Existente.Consumo.Add(excesso.Sub(aceito))})
	if err != nil {
		return err
	}
	if av.Insuficiente {
		return apperr.Conflict(fmt.Sprintf("Seu saldo flex (%s) não cobre o desconto deste orçamento (%s). Reduza o desconto antes de reabrir.", br.Reais(av.Saldo), br.Reais(excesso)))
	}
	rotulo := fmt.Sprintf("Orçamento nº %d reaberto", numero)
	if err := flex.Aplicar(ctx, tx, av, pedido, rotulo, pr.Nome, pr.AtorID()); err != nil {
		return err
	}
	return flex.MarcarAutorizacao(ctx, tx, dono, pedido, excesso, rotulo, pr.Nome, pr.AtorID())
}

// flexDevolverEZerarMarca devolve o consumo do orçamento (perdido) e limpa a marca de autorização: só se devolve o que foi pago e
// quem reabrir paga ou autoriza de novo. Consumo de mês encerrado não volta, e então a marca fica.
func flexDevolverEZerarMarca(ctx context.Context, tx pgx.Tx, dono, pedido uuid.UUID, rotulo, ator string, atorID uuid.UUID) error {
	antes, err := flex.Avaliar(ctx, tx, dono, pedido, flex.Alvo{})
	if err != nil {
		return err
	}
	devolvido, err := flex.DevolverConsumo(ctx, tx, dono, pedido, rotulo, ator, atorID)
	if err != nil {
		return err
	}
	marca, err := flex.ExcessoAutorizado(ctx, tx, pedido)
	if err != nil || !marca.IsPositive() || antes.Existente.Consumo.Sub(devolvido).IsPositive() {
		return err
	}
	return flex.MarcarAutorizacao(ctx, tx, dono, pedido, decimal.Zero, rotulo, ator, atorID)
}

// flexSaldoDe é o saldo flex do mês de quem está logado, para o campo mostrar antes de enviar (nil: flex desligado ou sem cadastro).
func flexSaldoDe(ctx context.Context, tx pgx.Tx) (*string, error) {
	cfg, err := flex.LerConfig(ctx, tx)
	if err != nil || !cfg.Ativo {
		return nil, err
	}
	id, _, err := acesso.FuncionarioDoPrincipal(ctx, tx)
	if err != nil || id == uuid.Nil {
		return nil, err
	}
	s, err := flex.Saldo(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	v := num.S2(s)
	return &v, nil
}

// flexAoExcluir devolve ao saldo o que o pedido lançou. Venda que volta a ser orçamento perde a verba e o crédito (não há mais
// faturamento), mas o desconto continua no orçamento e continua consumindo o saldo.
func flexAoExcluir(ctx context.Context, tx pgx.Tx, p Pedido, voltaOrcamento bool) error {
	pr := authctx.Atual(ctx)
	if !voltaOrcamento {
		return flex.EstornarPedido(ctx, tx, p.ID, fmt.Sprintf("Documento nº %d excluído", p.Numero()), pr.Nome, pr.AtorID())
	}
	dono, err := flex.DonoDoPedido(ctx, tx, p.ID)
	if err != nil || dono == uuid.Nil {
		return err
	}
	atual, err := flex.Avaliar(ctx, tx, dono, p.ID, flex.Alvo{})
	if err != nil {
		return err
	}
	av, err := flex.Avaliar(ctx, tx, dono, p.ID, flex.Alvo{Consumo: atual.Existente.Consumo})
	if err != nil {
		return err
	}
	return flex.Aplicar(ctx, tx, av, p.ID, fmt.Sprintf("Venda nº %d excluída (volta a orçamento)", p.Numero()), pr.Nome, pr.AtorID())
}
