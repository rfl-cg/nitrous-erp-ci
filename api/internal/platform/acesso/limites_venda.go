package acesso

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// Conferência dos limites de um documento (PERM-09/10, permissoes-v2.md §10.2): o único ponto de decisão das vendas, usado pelo HTTP,
// pelo MCP, pelo app de campo e pela conversa (todos gravam pelo mesmo service). Carrega de uma vez (duas consultas) só as chaves cujo
// módulo está em «sombra» ou «ativo»: em compat não lê nada (regra 11).

// LimitesDoDocumento são os limites da pessoa para as chaves pedidas, só dos módulos em sombra ou ativo.
type LimitesDoDocumento struct {
	p      authctx.Principal
	num    map[string]LimiteEfetivo
	conj   map[string]ConjuntoEfetivo
	piso   *PisoTabelas
	sombra map[string]bool // chaves em sombra: calculam e registram, mas não barram
}

// ModuloDoLimite: os limites de crédito («credito.») são conferidos na venda e seguem o modo de «vendas».
func ModuloDoLimite(chave string) string {
	if m := ModuloDe(Acao(chave)); m != "credito" {
		return m
	}
	return "vendas"
}

// ModoDaChave é o modo do motor para a chave (o do módulo dela, senão o do «*», senão compat).
func ModoDaChave(modos map[string]string, chave string) Modo {
	if forcarCompat.Load() {
		return ModoCompat
	}
	return ModoEm(modos, ModuloDoLimite(chave))
}

// CarregarLimites lê os limites das chaves para quem grava (o dono da chave de API vale o de quem a criou). Devolve nil, sem consultar o
// banco, quando nada está fora do compat. Falha de leitura só derruba a operação com alguma chave em «ativo».
func CarregarLimites(ctx context.Context, q ConsultaLimites, p authctx.Principal, loja uuid.UUID, chaves []string, agora time.Time) (*LimitesDoDocumento, error) {
	usuario := p.Beneficiado()
	if len(p.AcessoModos) == 0 || usuario == uuid.Nil {
		return nil, nil
	}
	var ler []string
	ativo := false
	out := &LimitesDoDocumento{p: p, num: map[string]LimiteEfetivo{}, conj: map[string]ConjuntoEfetivo{}, sombra: map[string]bool{}}
	for _, k := range chaves {
		switch ModoDaChave(p.AcessoModos, k) {
		case ModoSombra:
			out.sombra[k] = true
			ler = append(ler, k)
		case ModoAtivo:
			ativo = true
			ler = append(ler, k)
		}
	}
	if len(ler) == 0 {
		return nil, nil
	}
	e, err := LerEntradaLimite(ctx, q, p.TenantID, usuario, loja, ler, agora)
	if err != nil {
		if !ativo {
			slog.WarnContext(ctx, "acesso: falha ao ler limites em sombra", "err", err)
			return nil, nil
		}
		return nil, err
	}
	deleg := map[string]EntradaLimite{} // PERM-25: a entrada de cada delegante, lida uma vez
	for _, k := range ler {
		info, ok := InfoLimite(k)
		if !ok {
			continue
		}
		delegantes := delegantesDoModulo(ctx, usuario, k)
		entradaDe := func(id uuid.UUID) (EntradaLimite, error) {
			if x, ok := deleg[id.String()]; ok {
				return x, nil
			}
			x, err := LerEntradaLimite(ctx, q, p.TenantID, id, loja, ler, agora)
			deleg[id.String()] = x
			return x, err
		}
		switch {
		case k == LimitePrecoMinTabela:
			piso := ResolverPisoTabelas(e)
			for _, v := range delegantes {
				x, err := entradaDe(v.DeID)
				if err != nil {
					return nil, err
				}
				piso = piso.Mais(ResolverPisoTabelas(x))
			}
			if len(piso.Base)+len(piso.Tetos) > 0 {
				out.piso = &piso
			}
		case info.Tipo == TipoLimiteConjunto:
			c := ResolverConjunto(e, k)
			for _, v := range delegantes {
				x, err := entradaDe(v.DeID)
				if err != nil {
					return nil, err
				}
				c = c.Cortar(ResolverConjunto(x, k))
			}
			if !c.SemLimite() {
				out.conj[k] = c
			}
		default:
			n := ResolverLimite(e, info)
			for _, v := range delegantes {
				x, err := entradaDe(v.DeID)
				if err != nil {
					return nil, err
				}
				if n, err = comLimiteProprio(n.maisRestrito(ResolverLimite(x, info)), v, k); err != nil {
					return nil, err
				}
			}
			if !n.SemLimite() {
				out.num[k] = n
			}
		}
	}
	return out, nil
}

// Numero devolve o limite numérico ou booleano de uma chave que está em «ativo» e configurada.
func (l *LimitesDoDocumento) Numero(chave string) (LimiteEfetivo, bool) {
	if l == nil || l.sombra[chave] {
		return LimiteEfetivo{}, false
	}
	n, ok := l.num[chave]
	return n, ok
}

// Piso são as tabelas do preço mínimo por tabela (nil = sem piso).
func (l *LimitesDoDocumento) Piso() *PisoTabelas {
	if l == nil {
		return nil
	}
	return l.piso
}

// Configurado diz se alguma chave tem limite: sem isso o chamador não monta o documento.
func (l *LimitesDoDocumento) Configurado() bool {
	return l != nil && len(l.num)+len(l.conj) > 0 || l.Piso() != nil
}

// LinhaDoc é uma linha do documento de venda. Quantidade e preços na unidade base; Desconto é o desconto manual em R$ (promoção e cupom
// são decisão da empresa e não contam); Fator é o que sobra da linha depois do rateio do desconto geral.
type LinhaDoc struct {
	Indice       int
	Item         uuid.UUID
	Qtd          decimal.Decimal
	Cheio        decimal.Decimal // quantidade × preço como gravado (na embalagem, o digitado); zero = Qtd × Preco
	Preco        decimal.Decimal // preço unitário gravado
	Lista        decimal.Decimal // preço unitário da tabela (ou da regra de preço)
	Desconto     decimal.Decimal
	Fator        decimal.Decimal
	Custo        decimal.Decimal
	PisoBase     []decimal.Decimal // preço nas tabelas do piso da pessoa
	PisoTeto     []decimal.Decimal // preço nas tabelas do piso dos tetos
	Tabela       *uuid.UUID
	PrecoEditado bool
}

// ParcelaDoc é uma parcela: Dias = vencimento − data da venda.
type ParcelaDoc struct {
	Indice int
	Dias   int
	Valor  decimal.Decimal
	Forma  *uuid.UUID
}

// DocVenda é o que os limites olham num pedido.
type DocVenda struct {
	Total    decimal.Decimal
	Linhas   []LinhaDoc
	Parcelas []ParcelaDoc
	// VeCusto: quem grava pode ver custo; sem isso a mensagem do piso por custo não mostra o valor.
	VeCusto bool
}

// Excesso é um limite passado. Linha e Parcela valem -1 quando o excesso é do documento. Valor e Limite servem para saber se uma edição
// piorou o que já existia.
type Excesso struct {
	Chave   string
	Linha   int
	Parcela int
	Item    uuid.UUID
	Campo   string // campo do erro por linha (ex.: «itens.0.desconto»)
	Faixa   FaixaLimite
	Valor   decimal.Decimal
	Msg     string
	// Acima é quanto do valor, em R$, passa do livre (só os limites acumulados: o crédito pré-autorizado mede por aqui).
	Acima decimal.Decimal
}

// descontoDaLinha é o desconto manual da linha em % e o que ele tira em R$ do valor de referência (o preço da tabela quando o digitado é menor).
func descontoDaLinha(x LinhaDoc) (pctDesc, referencia, tirado decimal.Decimal) {
	cheio := x.Cheio
	if cheio.IsZero() {
		cheio = x.Qtd.Mul(x.Preco)
	}
	referencia = cheio.Add(x.Qtd.Mul(decimal.Max(x.Lista.Sub(x.Preco), decimal.Zero)))
	if !referencia.IsPositive() {
		return decimal.Zero, referencia, decimal.Zero
	}
	tirado = referencia.Sub(cheio.Sub(x.Desconto))
	return tirado.Div(referencia).Mul(centena).Round(2), referencia, tirado
}

// ExcedenteDescontoItem é quanto, em R$, o desconto das linhas passa do limite livre por item (com o que também passa do teto) e cada uma das linhas que
// passam: o item, o desconto em % (Valor) e os R$ além do livre (Acima), prontas para o Piora. Não mede nem registra nada: a conferência é o
// Avaliar.
func (l *LimitesDoDocumento) ExcedenteDescontoItem(d DocVenda) (total decimal.Decimal, linhas []Excesso) {
	n, ok := l.Numero(LimiteDescontoItem)
	if !ok || n.Livre == nil {
		return decimal.Zero, nil
	}
	for _, x := range d.Linhas {
		if !x.Qtd.IsPositive() {
			continue
		}
		desc, referencia, tirado := descontoDaLinha(x)
		faixa := n.Classificar(desc)
		if !desc.IsPositive() || faixa == FaixaLivre {
			continue
		}
		acima := decimal.Max(decimal.Zero, tirado.Sub(referencia.Mul(*n.Livre).Div(centena))).RoundCeil(2)
		total = total.Add(acima)
		linhas = append(linhas, Excesso{Chave: LimiteDescontoItem, Linha: x.Indice, Parcela: -1, Item: x.Item, Faixa: faixa, Valor: desc, Acima: acima})
	}
	return total, linhas
}

// Avaliar confere o documento e devolve todos os excessos de uma vez, na ordem das linhas. Em sombra só registra a divergência.
func (l *LimitesDoDocumento) Avaliar(d DocVenda) []Excesso {
	if !l.Configurado() {
		return nil
	}
	a := avaliacao{l: l}
	a.linhas(d)
	a.pagamento(d)
	a.total(d)
	var out []Excesso
	vistas := map[string]bool{}
	for _, e := range a.out {
		if l.sombra[e.Chave] {
			if !vistas[e.Chave] {
				vistas[e.Chave] = true
				registrarDivergencia(l.p, ModuloDoLimite(e.Chave), Acao("limite."+e.Chave), true, false, MotivoSombraMaisRestrita)
			}
			continue
		}
		MedirExcesso(e.Chave, e.Faixa)
		out = append(out, e)
	}
	return out
}

type avaliacao struct {
	l   *LimitesDoDocumento
	out []Excesso
}

// numero confere um valor contra a chave e, se passar, anota o excesso com a mensagem.
func (a *avaliacao) numero(chave string, v decimal.Decimal, e Excesso, msg func(lim decimal.Decimal) string) {
	n, ok := a.l.num[chave]
	if !ok {
		return
	}
	faixa := n.Classificar(v)
	if faixa == FaixaLivre {
		return
	}
	lim := n.Livre
	if faixa == FaixaNegado {
		lim = n.Teto
	}
	if lim == nil {
		lim = n.Teto
	}
	var x decimal.Decimal
	if lim != nil {
		x = *lim
	}
	e.Chave, e.Faixa, e.Valor, e.Msg = chave, faixa, v, msg(x)
	a.out = append(a.out, e)
}

// pode confere uma chave booleana (o valor 1 é «fazer»).
func (a *avaliacao) pode(chave string, e Excesso, msg string) {
	a.numero(chave, decimal.NewFromInt(1), e, func(decimal.Decimal) string { return msg })
}

func (a *avaliacao) conjunto(chave string, id uuid.UUID, e Excesso, msg string) {
	c, ok := a.l.conj[chave]
	if !ok {
		return
	}
	if f := c.Classificar(id); f != FaixaLivre {
		e.Chave, e.Faixa, e.Msg = chave, f, msg
		a.out = append(a.out, e)
	}
}

func pct(v decimal.Decimal) string { return v.StringFixed(2) + "%" }

var centena = decimal.NewFromInt(100)

func (a *avaliacao) linhas(d DocVenda) {
	for _, x := range d.Linhas {
		base := Excesso{Linha: x.Indice, Parcela: -1, Item: x.Item}
		campo := fmt.Sprintf("itens.%d.", x.Indice)
		em := func(c string) Excesso { e := base; e.Campo = campo + c; return e }
		if !x.Qtd.IsPositive() {
			continue
		}
		cheio := x.Cheio
		if cheio.IsZero() {
			cheio = x.Qtd.Mul(x.Preco)
		}
		if desc, _, _ := descontoDaLinha(x); desc.IsPositive() {
			a.numero(LimiteDescontoItem, desc, em("desconto"), func(lim decimal.Decimal) string {
				return fmt.Sprintf("Desconto de %s no item, acima do seu limite (%s).", pct(desc), pct(lim))
			})
		}
		fator := x.Fator
		if fator.IsZero() {
			fator = decimal.NewFromInt(1)
		}
		unit := cheio.Sub(x.Desconto).Mul(fator).Div(x.Qtd).Round(4) // preço efetivo por unidade, com o desconto geral rateado
		if x.Custo.IsPositive() {
			acima := unit.Sub(x.Custo).Div(x.Custo).Mul(centena).Round(2)
			a.numero(LimitePrecoMinCusto, acima, em("valor_unit"), func(lim decimal.Decimal) string {
				if !d.VeCusto {
					return "Preço abaixo do mínimo permitido para você."
				}
				return fmt.Sprintf("Preço %s por unidade fica abaixo do seu mínimo (custo mais %s: %s).", br.Reais(unit), pct(lim), br.Reais(x.Custo.Mul(centena.Add(lim)).Div(centena).Round(2)))
			})
		}
		if x.Lista.IsPositive() {
			abaixo := x.Lista.Sub(unit).Div(x.Lista).Mul(centena).Round(2)
			if abaixo.IsPositive() {
				a.numero(LimitePrecoMinTabelaPct, abaixo, em("valor_unit"), func(lim decimal.Decimal) string {
					return fmt.Sprintf("Preço %s por unidade fica %s abaixo da tabela (o seu máximo é %s).", br.Reais(unit), pct(abaixo), pct(lim))
				})
			}
		}
		if piso, ok := pisoDaLinha(x); ok && unit.LessThan(piso) {
			e := em("valor_unit")
			e.Chave, e.Faixa, e.Valor = LimitePrecoMinTabela, FaixaAprovacao, piso.Sub(unit)
			e.Msg = fmt.Sprintf("Preço %s por unidade fica abaixo do preço mínimo (%s).", br.Reais(unit), br.Reais(piso))
			a.out = append(a.out, e)
		}
		if x.PrecoEditado {
			a.pode(LimiteEditarPreco, em("valor_unit"), "Você não pode alterar o preço da tabela.")
		}
		if x.Tabela != nil {
			a.conjunto(LimiteTabelas, *x.Tabela, em("tabela_id"), "Tabela de preço não permitida para você.")
		}
	}
}

// pisoDaLinha: max(a mais barata das tabelas da pessoa, a mais cara das tabelas dos tetos).
func pisoDaLinha(x LinhaDoc) (decimal.Decimal, bool) {
	var piso decimal.Decimal
	achou := false
	if len(x.PisoBase) > 0 {
		piso, achou = slices.MinFunc(x.PisoBase, decimal.Decimal.Cmp), true
	}
	if len(x.PisoTeto) > 0 {
		t := slices.MaxFunc(x.PisoTeto, decimal.Decimal.Cmp)
		if !achou || t.GreaterThan(piso) {
			piso, achou = t, true
		}
	}
	return piso, achou
}

func (a *avaliacao) pagamento(d DocVenda) {
	if len(d.Parcelas) == 0 {
		return
	}
	doc := Excesso{Linha: -1, Parcela: -1, Campo: "parcelas"}
	for _, p := range d.Parcelas {
		if p.Forma != nil {
			a.conjunto(LimiteFormas, *p.Forma, Excesso{Linha: -1, Parcela: p.Indice, Campo: fmt.Sprintf("parcelas.%d.forma_id", p.Indice)}, "Forma de pagamento não permitida para você.")
		}
	}
	n := decimal.NewFromInt(int64(len(d.Parcelas)))
	a.numero(LimiteParcelasMax, n, doc, func(lim decimal.Decimal) string {
		return fmt.Sprintf("%d parcelas: o seu máximo é %s.", len(d.Parcelas), lim.StringFixed(0))
	})
	ultimo, soma, pesos, entrada := 0, decimal.Zero, decimal.Zero, decimal.Zero
	for _, p := range d.Parcelas {
		ultimo = max(ultimo, p.Dias)
		soma = soma.Add(p.Valor)
		pesos = pesos.Add(p.Valor.Mul(decimal.NewFromInt(int64(max(p.Dias, 0)))))
		if p.Dias <= 0 {
			entrada = entrada.Add(p.Valor)
		}
	}
	a.numero(LimitePrazoMax, decimal.NewFromInt(int64(ultimo)), doc, func(lim decimal.Decimal) string {
		return fmt.Sprintf("Última parcela em %d dias: o seu máximo é %s dias.", ultimo, lim.StringFixed(0))
	})
	if !soma.IsPositive() {
		return
	}
	medio := pesos.Div(soma).Round(2)
	a.numero(LimitePrazoMedio, medio, doc, func(lim decimal.Decimal) string {
		return fmt.Sprintf("Prazo médio de %s dias: o seu máximo é %s dias.", medio.StringFixed(2), lim.StringFixed(0))
	})
	if ultimo > 0 { // venda a prazo ou parcelada: a entrada mínima só vale aí
		e := entrada.Div(soma).Mul(centena).Round(2)
		a.numero(LimiteEntradaMin, e, doc, func(lim decimal.Decimal) string {
			return fmt.Sprintf("Entrada de %s: o seu mínimo é %s.", pct(e), pct(lim))
		})
	}
}

func (a *avaliacao) total(d DocVenda) {
	doc := Excesso{Linha: -1, Parcela: -1, Campo: "total"}
	a.numero(LimitePedidoMinimo, d.Total, doc, func(lim decimal.Decimal) string {
		return fmt.Sprintf("Pedido de %s abaixo do seu mínimo (%s).", br.Reais(d.Total), br.Reais(lim))
	})
	a.numero(LimiteValorMaxPedido, d.Total, doc, func(lim decimal.Decimal) string {
		return fmt.Sprintf("Pedido de %s acima do seu máximo (%s).", br.Reais(d.Total), br.Reais(lim))
	})
}

// Piora devolve os excessos de agora que não existiam (ou eram menores) no documento anterior: pedido já gravado não é reavaliado no que
// não mudou (mesma regra do REG-01). Compara por chave, item e parcela.
func Piora(antes, agora []Excesso) []Excesso {
	type k struct {
		chave   string
		item    uuid.UUID
		parcela int
	}
	menorEhPior := func(chave string) bool {
		info, ok := InfoLimite(chave)
		return ok && info.Direcao == DirecaoMin && info.Tipo == TipoLimiteNumero
	}
	ant := map[k]Excesso{}
	for _, e := range antes {
		ant[k{e.Chave, e.Item, e.Parcela}] = e
	}
	var out []Excesso
	for _, e := range agora {
		a, ok := ant[k{e.Chave, e.Item, e.Parcela}]
		if ok {
			if c := e.Valor.Cmp(a.Valor); c == 0 || c > 0 && menorEhPior(e.Chave) || c < 0 && !menorEhPior(e.Chave) {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

// LimiteDoVendedor é um limite da própria pessoa em palavras (o app de campo e a tela mostram; o valor de outra pessoa nunca sai daqui).
type LimiteDoVendedor struct {
	Chave string `json:"chave"`
	Nome  string `json:"nome"`
	Texto string `json:"texto" doc:"O que o limite permite, em palavras"`
}

// Resumo descreve os limites ativos e configurados, na ordem do catálogo.
func (l *LimitesDoDocumento) Resumo() []LimiteDoVendedor {
	out := []LimiteDoVendedor{}
	if !l.Configurado() {
		return out
	}
	for _, info := range CatalogoLimites() {
		if l.sombra[info.Chave] {
			continue
		}
		var texto string
		if n, ok := l.num[info.Chave]; ok {
			texto = textoNumero(info, n)
		} else if c, ok := l.conj[info.Chave]; ok {
			texto = fmt.Sprintf("Só as liberadas para você (%d livre(s), %d com aprovação).", len(c.Livre), len(c.Aprovacao))
		} else if info.Chave == LimitePrecoMinTabela && l.piso != nil {
			texto = "O preço não pode ficar abaixo da tabela de piso."
		} else {
			continue
		}
		out = append(out, LimiteDoVendedor{Chave: info.Chave, Nome: info.Nome, Texto: texto})
	}
	return out
}

func textoNumero(info ChaveLimite, n LimiteEfetivo) string {
	if info.Tipo == TipoLimiteBooleano {
		switch n.Classificar(decimal.NewFromInt(1)) {
		case FaixaLivre:
			return "Permitido."
		case FaixaAprovacao:
			return "Só com aprovação."
		}
		return "Não permitido."
	}
	val := func(v decimal.Decimal) string {
		switch info.Unidade {
		case "%":
			return v.String() + "%"
		case "R$":
			return br.Reais(v)
		case "horas", "dias":
			return v.String() + " " + info.Unidade
		}
		return v.String()
	}
	inicio, resto := "Até ", "com aprovação até "
	if info.Direcao == DirecaoMin {
		inicio, resto = "A partir de ", "com aprovação a partir de "
	}
	texto := ""
	switch {
	case n.Livre != nil:
		texto = inicio + val(*n.Livre)
		if n.Teto != nil && !n.Teto.Equal(*n.Livre) {
			texto += ", " + resto + val(*n.Teto)
		} else if n.Teto == nil {
			texto += ", acima disso com aprovação"
		}
	case n.Teto != nil:
		texto = inicio + val(*n.Teto) + " (acima disso não pode)"
	}
	return texto + "."
}

// ConjuntoDe devolve as opções que um conjunto ativo deixa escolher (livres e com aprovação); ok = há restrição.
func (l *LimitesDoDocumento) ConjuntoDe(chave string) (ids []uuid.UUID, ok bool) {
	if l == nil || l.sombra[chave] {
		return nil, false
	}
	c, ok := l.conj[chave]
	if !ok || c.TudoAprov {
		return nil, false
	}
	return append(slices.Clone(c.Livre), c.Aprovacao...), true
}

// ComLimitesVenda compartilha a leitura do pedido com a conferência de crédito na mesma transação.
type chaveVenda struct{ loja uuid.UUID }

func ComLimitesVenda(ctx context.Context, tx ConsultaLimites, loja uuid.UUID, chaves []string) (context.Context, error) {
	p := authctx.Atual(ctx)
	if ModoDaChave(p.AcessoModos, "vendas.valor_max_pedido") == ModoCompat {
		return ctx, nil
	}
	l, err := CarregarLimites(ctx, tx, p, loja, chaves, time.Now())
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, chaveVenda{loja}, l), nil
}
func LimitesVenda(ctx context.Context, tx ConsultaLimites, loja uuid.UUID, chaves []string) (*LimitesDoDocumento, error) {
	if l, ok := ctx.Value(chaveVenda{loja}).(*LimitesDoDocumento); ok {
		return l, nil
	}
	return CarregarLimites(ctx, tx, authctx.Atual(ctx), loja, chaves, time.Now())
}

const DescontoMensal = "vendas.desconto_mensal_valor"
const VendaDiaria = "vendas.valor_max_dia"
