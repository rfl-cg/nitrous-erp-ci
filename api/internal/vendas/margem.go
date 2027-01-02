package vendas

import (
	"context"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
)

// OE-03: margem no pedido e venda abaixo do custo.
//
// Custo, lucro e margem só saem da API para quem tem relatorios.custos.ver (decisão do Rafael, 16/11/2026); para os demais
// os campos de custo vêm vazios e custo_visivel vem falso. A regra "abaixo do custo" é da empresa: ConfigVendas.AbaixoCusto
// (nao = como sempre foi, avisar ou bloquear). Bloqueada, a venda passa com a permissão vendas.vendas.abaixo_custo ou com o
// código de gerente.
const (
	permCustos      = "relatorios.custos.ver"
	permAbaixoCusto = "vendas.vendas.abaixo_custo"
)

func podeVerCusto(ctx context.Context) bool { return authctx.Atual(ctx).Can(permCustos) }

// paraSaida prepara o pedido para sair pela API: com permissão, calcula lucro e margem; sem ela, esconde todo o custo.
func paraSaida(ctx context.Context, p *Pedido) {
	if !podeVerCusto(ctx) {
		p.CustoVisivel = false
		p.CustoTotal, p.Lucro, p.MargemPct = "", "", ""
		for i := range p.Itens {
			p.Itens[i].CustoUnit, p.Itens[i].CustoTotal, p.Itens[i].Lucro, p.Itens[i].MargemPct = "", "", "", ""
			p.Itens[i].AbaixoCusto = false
		}
		return
	}
	p.CustoVisivel = true
	preencherMargem(p)
}

// fatorDescontoGeral é a fração que sobra do valor das linhas depois do desconto geral do pedido (rateado em proporção).
func fatorDescontoGeral(somaLinhas, descGeral decimal.Decimal) decimal.Decimal {
	if !somaLinhas.IsPositive() || !descGeral.IsPositive() {
		return decimal.NewFromInt(1)
	}
	f := decimal.NewFromInt(1).Sub(descGeral.Div(somaLinhas))
	if f.IsNegative() {
		return decimal.Zero
	}
	return f
}

// preencherMargem calcula, por linha e no total, lucro e margem sobre o que a venda realmente recebe (depois dos descontos
// da linha e do geral; o frete não entra). Linha sem custo cadastrado fica sem margem e é contada em ItensSemCusto.
func preencherMargem(p *Pedido) {
	soma := decimal.Zero
	for _, it := range p.Itens {
		if !it.contaNoTotal() {
			continue
		}
		st := num.DecOuZero(it.Subtotal)
		soma = soma.Add(st)
	}
	descGeral := num.DecOuZero(p.DescontoValor)
	fator := fatorDescontoGeral(soma, descGeral)
	receita, custo := decimal.Zero, decimal.Zero
	p.ItensSemCusto = 0
	for i := range p.Itens {
		it := &p.Itens[i]
		if !it.contaNoTotal() { // ORC-03: opcional não aceito não entra na margem
			it.Lucro, it.MargemPct, it.AbaixoCusto = "", "", false
			continue
		}
		q := num.DecOuZero(it.Quantidade)
		st := num.DecOuZero(it.Subtotal)
		cu := num.DecOuZero(it.CustoUnit)
		ef := st.Mul(fator)
		it.Lucro, it.MargemPct, it.AbaixoCusto = "", "", false
		if !cu.IsPositive() { // sem custo: fora da receita e do custo do pedido (senão a margem sai inflada)
			p.ItensSemCusto++
			continue
		}
		c := q.Mul(cu)
		receita = receita.Add(ef)
		custo = custo.Add(c)
		it.Lucro = ef.Sub(c).StringFixed(2)
		if ef.IsPositive() {
			it.MargemPct = ef.Sub(c).Div(ef).Mul(decimal.NewFromInt(100)).StringFixed(2)
		}
		it.AbaixoCusto = ef.LessThan(c)
	}
	p.Lucro, p.MargemPct = receita.Sub(custo).StringFixed(2), ""
	if receita.IsPositive() {
		p.MargemPct = receita.Sub(custo).Div(receita).Mul(decimal.NewFromInt(100)).StringFixed(2)
	}
}

// linhasAbaixoCusto devolve os índices das linhas cujo valor recebido (depois dos descontos) é menor que o custo.
// descGeral é o desconto geral em R$. Linha sem custo cadastrado não conta. As linhas iguais às que o documento já
// tinha (mesmo produto, valor e desconto) ficam de fora, para editar uma observação não esbarrar em venda antiga.
func linhasAbaixoCusto(linhas []linha, descGeral decimal.Decimal, antes *Pedido) []int {
	soma := decimal.Zero
	for _, l := range linhas {
		soma = soma.Add(l.sub)
	}
	fator := fatorDescontoGeral(soma, descGeral)
	var out []int
	for i, l := range linhas {
		if !l.custo.IsPositive() || !l.qtd.IsPositive() {
			continue
		}
		if !l.sub.Mul(fator).LessThan(l.qtd.Mul(l.custo)) {
			continue
		}
		if antes != nil && igualAoAnterior(l, *antes, descGeral, fator) {
			continue
		}
		out = append(out, i)
	}
	return out
}

// igualAoAnterior diz se a linha já era assim no documento. Subir o desconto geral piora todas as linhas, então só isenta
// quando o desconto geral não ficou pior do que era (fator = fração do valor das linhas que sobra depois dele).
func igualAoAnterior(l linha, antes Pedido, descGeral, fator decimal.Decimal) bool {
	somaAntes := decimal.Zero
	for _, it := range antes.Itens {
		st := num.DecOuZero(it.Subtotal)
		somaAntes = somaAntes.Add(st)
	}
	descAntes := num.DecOuZero(antes.DescontoValor)
	if fator.LessThan(fatorDescontoGeral(somaAntes, descAntes)) {
		return false
	}
	for _, it := range antes.Itens {
		if it.ItemID != l.itemID {
			continue
		}
		v := num.DecOuZero(it.ValorUnit)
		d := num.DecOuZero(it.Desconto)
		dp := num.DecOuZero(it.DescontoPromocao)
		dc := num.DecOuZero(it.DescontoCupom)
		if v.Equal(l.valor) && d.Equal(l.desc) && it.DescontoTipo == l.descTipo && dp.Equal(l.descPromo) && dc.Equal(l.descCupom) {
			return true
		}
	}
	return false
}

// textoAbaixoCusto é a expressão usada nos avisos e erros de venda abaixo do custo. Quem não vê custo (S-08) não pode
// deduzir o custo pela mensagem, então para essa pessoa o texto é genérico.
func textoAbaixoCusto(ctx context.Context) string {
	if podeVerCusto(ctx) {
		return "Preço abaixo do custo"
	}
	return "Preço abaixo do mínimo permitido"
}

func avisoAbaixoCusto(ctx context.Context, nomes []string) string {
	return fmt.Sprintf("%s: %s.", textoAbaixoCusto(ctx), strings.Join(nomes, ", "))
}
