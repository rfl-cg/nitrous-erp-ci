package num

import "github.com/shopspring/decimal"

// Rateios do projeto (DUP-249): dividir um valor entre partes tem QUATRO regras, e cada uma existe porque o resultado em centavos
// é diferente e há teste ou golden que depende dele. Não unifique sem decisão (PENDENCIAS.md, OE-22 e TEST-105).
//  1. Acumulado (RatearAcumulado): arredonda o ACUMULADO e tira o que já foi dado. Descontos de promoção e cupom, devolução parcial.
//     Há cópias locais de propósito em relatorios.ratear (devolve o total na última linha sem peso positivo) e em itens, que só chama.
//  2. Maiores frações (fiscal/notas.ratear, local): o resto de centavos vai para as maiores frações; os goldens fiscais dependem dela.
//  3. Truncado (RatearTruncado e RatearIgual, aqui): trunca cada parte e a última leva o resto; RatearIgual arredonda cada parte e a última
//     leva a diferença. Recebível de cartão (adquirentes/financeiro) e rateio por plano e centro do lançamento (financeiro.repartir).
//     Os dois deixam o centavo que sobra em lados diferentes (TEST-105 fixa isso).
//  4. Por prioridade: a cascata de descontos do pedido (manual, promoção, cupom), cada etapa sobre o que sobrou da anterior, com o teto
//     de cada linha (RatearAcumulado com tetos).

// RatearAcumulado divide total (em reais, com 2 casas) em proporção aos pesos, arredondando o ACUMULADO e tirando o que já foi dado: o resto
// de centavos fica distribuído e a soma fecha com o total (100,00 em três pesos iguais dá 33,33 · 33,34 · 33,33: o centavo cai na parte
// do meio, não na última). É a regra «por acumulado» (a mesma de relatorios.ratear e da devolução
// parcial), diferente da de maiores frações de fiscal/notas. Sem pesos positivos devolve zeros.
//
// tetos (opcional, do mesmo tamanho dos pesos) limita cada parte (ex.: o desconto de uma linha não passa do valor dela); com teto, a
// soma pode ficar abaixo do total quando os tetos não comportam tudo (quem chama desconta só o que coube). Nunca devolve parte negativa.
// Se tetos não tem o mesmo tamanho dos pesos, são ignorados (sem pânico), como se não houvesse teto.
func RatearAcumulado(total decimal.Decimal, pesos, tetos []decimal.Decimal) []decimal.Decimal {
	out := make([]decimal.Decimal, len(pesos))
	soma := decimal.Zero
	for _, p := range pesos {
		soma = soma.Add(p)
	}
	if !soma.IsPositive() || !total.IsPositive() {
		return out
	}
	acum, dado := decimal.Zero, decimal.Zero
	for i, p := range pesos {
		acum = acum.Add(p)
		parte := acum.Mul(total).Div(soma).Round(2).Sub(dado)
		if len(tetos) == len(pesos) {
			parte = decimal.Min(parte, tetos[i])
		}
		if parte.IsNegative() {
			parte = decimal.Zero
		}
		out[i] = parte
		dado = dado.Add(parte)
	}
	return out
}

// RatearIgual divide o total em n partes de centavos; a última leva a diferença (a soma das partes é sempre o total).
// Sem partes (n <= 0) devolve lista vazia, como RatearTruncado sem pesos.
func RatearIgual(total decimal.Decimal, n int) []decimal.Decimal {
	if n <= 0 {
		return nil
	}
	out := make([]decimal.Decimal, n)
	if n == 1 {
		out[0] = total
		return out
	}
	each := total.Div(decimal.NewFromInt(int64(n))).Round(2)
	soma := decimal.Zero
	for i := 0; i < n-1; i++ {
		out[i] = each
		soma = soma.Add(each)
	}
	out[n-1] = total.Sub(soma)
	return out
}

// RatearTruncado divide o total entre as partes na proporção dos pesos, em centavos truncados; a última leva a diferença, então a soma das
// partes é sempre o total e nenhuma passa dele. Pesos sem soma positiva viram partes iguais (RatearIgual).
func RatearTruncado(total decimal.Decimal, pesos []decimal.Decimal) []decimal.Decimal {
	n := len(pesos)
	if n == 0 {
		return nil
	}
	base := decimal.Zero
	for _, p := range pesos {
		base = base.Add(p)
	}
	if !base.IsPositive() {
		return RatearIgual(total, n)
	}
	out := make([]decimal.Decimal, n)
	dado := decimal.Zero
	for i := 0; i < n-1; i++ {
		out[i] = total.Mul(pesos[i]).Div(base).Truncate(2)
		dado = dado.Add(out[i])
	}
	out[n-1] = total.Sub(dado)
	return out
}
