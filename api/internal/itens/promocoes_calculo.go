package itens

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// OE-22 / LX-10: o cálculo das promoções e do cupom. É puro (sem banco), em centavos e determinístico: as mesmas linhas e as
// mesmas promoções dão sempre os mesmos descontos, na tela, no pedido e no MCP.
//
// Ordem (decidida pelo Rafael em 16/11/2026): preço da tabela (OE-24, já está em cada linha) → promoção de maior prioridade →
// cupom. O desconto vai rateado nas linhas, nunca como linha negativa (a nota fiscal sai com o desconto por item), e fica separado
// do desconto manual. Brinde («leve 3 pague 2») é desconto na própria linha: a linha cai para o valor cobrado, então não paga comissão.
//
// Regras de escolha:
//   - uma linha recebe no máximo uma promoção: a de maior prioridade; empate: escopo mais específico (item > grupo > pedido), a mais
//     antiga, e por fim o id (o cadastro recusa duas promoções que se encontram com a mesma prioridade);
//   - linha com preço digitado à mão (Travada) não recebe promoção: quem digitou o preço decidiu;
//   - «leve N pague M» vale por linha (o mesmo produto) e o combo consome as linhas dos seus componentes.

// LinhaPromo é a linha de um pedido como o cálculo a enxerga.
type LinhaPromo struct {
	ItemID  uuid.UUID
	PaiID   *uuid.UUID      // produto pai, quando a linha é uma variação
	GrupoID *uuid.UUID      // grupo do produto (o do pai, numa variação)
	Qtd     decimal.Decimal // na unidade base
	Cheio   decimal.Decimal // quantidade × valor unitário, arredondado em centavos
	Manual  decimal.Decimal // desconto manual da linha em R$
	Travada bool
}

type AlvoPromocao struct {
	ItemID  *uuid.UUID
	GrupoID *uuid.UUID
	Qtd     decimal.Decimal // combo: quantidade de cada componente
}

type PromocaoAtiva struct {
	ID          uuid.UUID
	Nome        string
	Tipo        string // percentual | preco_fixo | leve_n_pague_m | combo
	Escopo      string // item | grupo | pedido
	Valor       decimal.Decimal
	LeveN       int
	PagueM      int
	QtdMinima   decimal.Decimal
	ValorMinimo decimal.Decimal
	Prioridade  int
	Alvos       []AlvoPromocao
	Criada      time.Time
	Inicio, Fim string // vigência (AAAA-MM-DD; vazio = sem limite). O cálculo não as lê: quem carrega já filtrou pela data
}

// DescontoLinha é o resultado por linha.
type DescontoLinha struct {
	PromocaoID *uuid.UUID
	Origem     string // «Promoção X · 20%»
	Promocao   decimal.Decimal
	Cupom      decimal.Decimal
}

// CupomAtivo é um cupom já conferido (existe, vale hoje e tem uso sobrando).
type CupomAtivo struct {
	ID          uuid.UUID
	Codigo      string
	Tipo        string // percentual | valor
	Valor       decimal.Decimal
	ValorMinimo decimal.Decimal
}

var (
	cem      = decimal.NewFromInt(100)
	rankEsco = map[string]int{"item": 3, "grupo": 2, "pedido": 1}
)

func casaAlvo(l LinhaPromo, a AlvoPromocao) bool {
	switch {
	case a.ItemID != nil:
		return *a.ItemID == l.ItemID || (l.PaiID != nil && *a.ItemID == *l.PaiID)
	case a.GrupoID != nil:
		return l.GrupoID != nil && *a.GrupoID == *l.GrupoID
	}
	return false
}

func (p PromocaoAtiva) casa(l LinhaPromo) bool {
	if p.Escopo == "pedido" {
		return true
	}
	for _, a := range p.Alvos {
		if casaAlvo(l, a) {
			return true
		}
	}
	return false
}

func disponivel(l LinhaPromo, promo decimal.Decimal) decimal.Decimal {
	return decimal.Max(l.Cheio.Sub(l.Manual).Sub(promo), decimal.Zero)
}

func brl(v decimal.Decimal) string { return br.VirgulaDe(v, 2) }

// CalcularPromocoes devolve o desconto promocional de cada linha (mesma ordem de entrada).
func CalcularPromocoes(linhas []LinhaPromo, promos []PromocaoAtiva) []DescontoLinha {
	out := make([]DescontoLinha, len(linhas))
	ps := slices.Clone(promos)
	slices.SortStableFunc(ps, func(a, b PromocaoAtiva) int {
		switch {
		case a.Prioridade != b.Prioridade:
			return b.Prioridade - a.Prioridade
		case rankEsco[a.Escopo] != rankEsco[b.Escopo]:
			return rankEsco[b.Escopo] - rankEsco[a.Escopo]
		case !a.Criada.Equal(b.Criada):
			return a.Criada.Compare(b.Criada)
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	tomada := make([]bool, len(linhas))
	for _, p := range ps {
		if p.Tipo == "combo" {
			aplicaCombo(p, linhas, out, tomada)
			continue
		}
		var idx []int
		soma := decimal.Zero
		for i, l := range linhas {
			if tomada[i] || l.Travada || !l.Qtd.IsPositive() || !p.casa(l) || l.Qtd.LessThan(p.QtdMinima) {
				continue
			}
			idx = append(idx, i)
			soma = soma.Add(l.Cheio)
		}
		if len(idx) == 0 || soma.LessThan(p.ValorMinimo) {
			continue
		}
		for _, i := range idx {
			l := linhas[i]
			var d decimal.Decimal
			var txt string
			switch p.Tipo {
			case "percentual":
				d = l.Cheio.Mul(p.Valor).Div(cem).Round(2)
				txt = fmt.Sprintf("%s%%", p.Valor.String())
			case "preco_fixo":
				d = l.Cheio.Sub(l.Qtd.Mul(p.Valor).Round(2))
				txt = "R$ " + brl(p.Valor) + " cada"
			case "leve_n_pague_m":
				n, m := decimal.NewFromInt(int64(p.LeveN)), decimal.NewFromInt(int64(p.PagueM))
				gratis := l.Qtd.Div(n).Floor().Mul(n.Sub(m))
				d = l.Cheio.Mul(gratis).Div(l.Qtd).Round(2)
				txt = fmt.Sprintf("leve %d pague %d", p.LeveN, p.PagueM)
			}
			d = decimal.Min(d, disponivel(l, decimal.Zero))
			if !d.IsPositive() {
				continue // a promoção não melhora o preço desta linha: segue para a próxima promoção
			}
			id := p.ID
			out[i] = DescontoLinha{PromocaoID: &id, Origem: "Promoção " + p.Nome + " · " + txt, Promocao: d}
			tomada[i] = true
		}
	}
	return out
}

// aplicaCombo: o combo vale quando todos os componentes estão no pedido; k combos completos custam k × valor. O desconto (valor
// de lista dos componentes − preço do combo) é rateado nas linhas usadas, em proporção ao valor de cada uma.
func aplicaCombo(p PromocaoAtiva, linhas []LinhaPromo, out []DescontoLinha, tomada []bool) {
	if len(p.Alvos) == 0 {
		return
	}
	disp := func(i int, a AlvoPromocao) bool {
		return !tomada[i] && !linhas[i].Travada && linhas[i].Qtd.IsPositive() && casaAlvo(linhas[i], a)
	}
	k := decimal.Zero
	for n, a := range p.Alvos {
		tem := decimal.Zero
		for i := range linhas {
			if disp(i, a) {
				tem = tem.Add(linhas[i].Qtd)
			}
		}
		c := tem.Div(a.Qtd).Floor()
		if n == 0 || c.LessThan(k) {
			k = c
		}
	}
	if !k.IsPositive() {
		return
	}
	valores := map[int]decimal.Decimal{}
	var ordem []int
	lista := decimal.Zero
	for _, a := range p.Alvos {
		falta := k.Mul(a.Qtd)
		for i := range linhas {
			if !falta.IsPositive() {
				break
			}
			if !disp(i, a) {
				continue
			}
			usa := decimal.Min(falta, linhas[i].Qtd)
			v := linhas[i].Cheio.Mul(usa).Div(linhas[i].Qtd)
			if _, ja := valores[i]; !ja {
				ordem = append(ordem, i)
			}
			valores[i] = valores[i].Add(v)
			lista = lista.Add(v)
			falta = falta.Sub(usa)
		}
	}
	total := lista.Round(2).Sub(k.Mul(p.Valor).Round(2))
	if !total.IsPositive() {
		return
	}
	slices.Sort(ordem)
	rateio := ratear(total, ordem, func(i int) decimal.Decimal { return valores[i] }, func(i int) decimal.Decimal { return disponivel(linhas[i], decimal.Zero) })
	id := p.ID
	for n, i := range ordem {
		tomada[i] = true
		if rateio[n].IsPositive() {
			out[i] = DescontoLinha{PromocaoID: &id, Origem: "Promoção " + p.Nome + " · combo", Promocao: rateio[n]}
		}
	}
}

// ratear divide total entre os índices em proporção a peso (num.RatearAcumulado), com o teto de cada linha.
func ratear(total decimal.Decimal, idx []int, peso, teto func(int) decimal.Decimal) []decimal.Decimal {
	pesos, tetos := make([]decimal.Decimal, len(idx)), make([]decimal.Decimal, len(idx))
	for n, i := range idx {
		pesos[n], tetos[n] = peso(i), teto(i)
	}
	return num.RatearAcumulado(total, pesos, tetos)
}

// CalcularCupom rateia o cupom nas linhas, sobre o que sobrou depois do desconto manual e da promoção. Devolve o total do cupom
// e, quando o cupom não vale para este pedido, a mensagem.
func CalcularCupom(linhas []LinhaPromo, desc []DescontoLinha, c CupomAtivo) (decimal.Decimal, string) {
	var idx []int
	base := decimal.Zero
	for i, l := range linhas {
		if d := disponivel(l, desc[i].Promocao); d.IsPositive() {
			idx = append(idx, i)
			base = base.Add(d)
		}
	}
	if !base.IsPositive() {
		return decimal.Zero, "O pedido não tem valor a descontar."
	}
	if c.ValorMinimo.IsPositive() && base.LessThan(c.ValorMinimo) {
		return decimal.Zero, fmt.Sprintf("O cupom %s é válido para compras a partir de R$ %s.", c.Codigo, brl(c.ValorMinimo))
	}
	total := c.Valor
	if c.Tipo == "percentual" {
		total = base.Mul(c.Valor).Div(cem).Round(2)
	}
	total = decimal.Min(total, base)
	rateio := ratear(total, idx, func(i int) decimal.Decimal { return disponivel(linhas[i], desc[i].Promocao) }, func(i int) decimal.Decimal { return disponivel(linhas[i], desc[i].Promocao) })
	feito := decimal.Zero
	for n, i := range idx {
		desc[i].Cupom = rateio[n]
		feito = feito.Add(rateio[n])
	}
	return feito, ""
}
