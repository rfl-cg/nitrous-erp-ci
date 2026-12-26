// Package devolucao reúne a conta única das devoluções parciais: a escolha das linhas pedidas (ordem existe, não repetida,
// casas da quantidade, positiva, dentro do disponível) e o valor proporcional de cada uma. A devolução de venda
// (vendas/devolucoes.go) e a devolução ao fornecedor (estoque/devolucoes_compra.go) chamam este pacote; cada lado só diz o que é
// «disponível», as mensagens próprias e o que fecha a linha. O estoque e o financeiro continuam nos services.
package devolucao

import (
	"fmt"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// ItemDevolver é o par que os dois pedidos (venda e compra) trazem em cada linha: o nº da linha e a quantidade em texto.
type ItemDevolver struct {
	Ordem      int
	Quantidade string
}

// Regra diz como cada lado enxerga as suas linhas.
type Regra[L any] struct {
	// NaoExiste é a mensagem do campo «ordem» quando o nº da linha não está entre as linhas (ex.: «Esta linha não existe na venda.»).
	NaoExiste string
	// Disponivel é o que ainda pode voltar da linha.
	Disponivel func(l L) decimal.Decimal
	// Recusa (opcional) devolve a mensagem do campo «ordem» quando a linha não pode voltar de jeito nenhum (ex.: serviço); vazio libera.
	// Roda depois de conferir que a quantidade é positiva e antes de conferir o disponível.
	Recusa func(l L, q decimal.Decimal) string
	// Excede devolve a mensagem do campo «quantidade» quando q passa do disponível.
	Excede func(l L, q decimal.Decimal) string
	// Valor é o valor de q unidades da linha (normalmente ValorProporcional).
	Valor func(l L, q decimal.Decimal) decimal.Decimal
}

// Escolha é uma linha aceita, com a quantidade e o valor que voltam.
type Escolha[L any] struct {
	Linha L
	Qtd   decimal.Decimal
	Valor decimal.Decimal
}

// ValorProporcional é o valor de q unidades de uma linha de `total` unidades e valor `liquido`, com `jaValor` já devolvido.
// Quando q fecha a linha (fechaLinha), sai o valor que falta, para a soma das devoluções fechar com o documento; senão,
// o proporcional arredondado a 2 casas, nunca acima do que falta. Linha sem unidades (total não positivo: quantidade que
// arredondou para zero ou pedido migrado) não tem proporção: sai zero, em vez do pânico da divisão por zero.
func ValorProporcional(liquido, jaValor, total, q decimal.Decimal, fechaLinha bool) decimal.Decimal {
	resto := liquido.Sub(jaValor)
	if fechaLinha {
		return resto
	}
	if !total.IsPositive() {
		return decimal.Zero
	}
	return decimal.Min(liquido.Mul(q).Div(total).Round(2), resto)
}

// ValorUnitario é o valor de uma unidade da linha (`liquido` / `total`, a 4 casas), o que a tela de devolução mostra. Linha sem
// unidades (total não positivo) tem valor unitário zero, como a compra já fazia; a venda dividia por zero e entrava em pânico.
func ValorUnitario(liquido, total decimal.Decimal) decimal.Decimal {
	if !total.IsPositive() {
		return decimal.Zero
	}
	return liquido.Div(total).Round(4)
}

// EscolherLinhas confere cada item pedido contra as linhas (ordem 1..len) e devolve as escolhas e o total. Os erros vão para f,
// nos campos itens.N.ordem e itens.N.quantidade; quem chama confere f.Err() depois. `casas` é a precisão das quantidades da
// empresa (nil não limita); o que sobra da linha sempre pode voltar, mesmo que a empresa tenha reduzido as casas depois.
func EscolherLinhas[L any](f apperr.Fields, itens []ItemDevolver, linhas []L, regra Regra[L], casas *int32) ([]Escolha[L], decimal.Decimal) {
	escolhas := []Escolha[L]{}
	vistos := map[int]bool{}
	total := decimal.Zero
	for i, it := range itens {
		campo := fmt.Sprintf("itens.%d.", i)
		if it.Ordem < 1 || it.Ordem > len(linhas) {
			f.Add(campo+"ordem", regra.NaoExiste)
			continue
		}
		if vistos[it.Ordem] {
			f.Add(campo+"ordem", "Esta linha foi informada duas vezes.")
			continue
		}
		vistos[it.Ordem] = true
		l := linhas[it.Ordem-1]
		disp := regra.Disponivel(l)
		q := num.DecimalOperacional(f, campo+"quantidade", it.Quantidade)
		if casas != nil && !q.Equal(disp) && !q.Equal(q.Truncate(*casas)) {
			f.Add(campo+"quantidade", fmt.Sprintf("Informe um número com no máximo %d casas decimais.", *casas))
			continue
		}
		if _, ok := num.QuantidadePositivaOk(f, campo+"quantidade", q); !ok {
			continue
		}
		if regra.Recusa != nil {
			if msg := regra.Recusa(l, q); msg != "" {
				f.Add(campo+"ordem", msg)
				continue
			}
		}
		if q.GreaterThan(disp) {
			f.Add(campo+"quantidade", regra.Excede(l, q))
			continue
		}
		v := regra.Valor(l, q)
		escolhas = append(escolhas, Escolha[L]{Linha: l, Qtd: q, Valor: v})
		total = total.Add(v)
	}
	return escolhas, total
}
