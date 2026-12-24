package num

import (
	"testing"

	"github.com/shopspring/decimal"
)

// QUAL-54: onde cai o centavo em cada regra de rateio do `num`. Os comentários do projeto («a última leva o resto», «o centavo
// sobra na última», «por acumulado») dizem onde o centavo fica; este teste de tabela fixa a posição no código, para o comentário e a
// regra não divergirem sem alguém reprovar. Sem banco. O TEST-105 já fixa Igual x Truncado em 0,05 e a tabela de pesos
// (rateio_truncado_test.go); aqui entra o RatearAcumulado e a comparação lado a lado no mesmo caso.
// Se alguém mudar a regra de propósito, o caso muda aqui junto com o cabeçalho de rateio.go.
func TestRateioOndeCaiOCentavo(t *testing.T) {
	cem, tres := rd("100.00"), 3
	iguais := []decimal.Decimal{rd("1"), rd("1"), rd("1")}
	casos := []struct {
		regra string
		got   []decimal.Decimal
		want  string
		onde  string
	}{
		{"RatearAcumulado", RatearAcumulado(cem, iguais, nil), "33.33|33.34|33.33", "no meio: o acumulado arredonda (66,67) e tira o que já foi dado"},
		{"RatearTruncado", RatearTruncado(cem, iguais), "33.33|33.33|33.34", "na última, que leva a diferença dos truncados"},
		{"RatearIgual", RatearIgual(cem, tres), "33.33|33.33|33.34", "na última, que leva a diferença dos arredondados"},
	}
	for _, c := range casos {
		t.Run(c.regra, func(t *testing.T) {
			if got := partesTexto(c.got); got != c.want {
				t.Fatalf("%s 100,00 em 3 = %s; esperava %s (o centavo cai %s)", c.regra, got, c.want, c.onde)
			}
			if !somaDe(c.got).Equal(cem) {
				t.Fatalf("%s: a soma %s não fecha o total", c.regra, somaDe(c.got))
			}
		})
	}
}

// 0,05 em duas partes iguais no RatearAcumulado: o acumulado 0,025 arredonda para 0,03 (meio para cima) e a segunda leva o que
// falta, então o centavo que sobra fica na PRIMEIRA (0,03 · 0,02). O TEST-105 (TestRatearECentavoQueSobra) já fixa Igual (primeira)
// e Truncado (última) neste mesmo caso; aqui só entra o que faltava, a regra por acumulado.
func TestRateioOCentavoDeCincoEmDuas(t *testing.T) {
	pesos := []decimal.Decimal{rd("1"), rd("1")}
	if got := partesTexto(RatearAcumulado(rd("0.05"), pesos, nil)); got != "0.03|0.02" {
		t.Errorf("RatearAcumulado = %s; esperava 0.03|0.02 (o centavo na primeira)", got)
	}
}

// No Truncado a última parte leva o resto; no Acumulado a posição do centavo depende dos pesos. Com pesos 33,67 · 33,67 · 33,66
// (soma 101) o acumulado dá 33,34 · 33,33 · 33,33 (o centavo na primeira) e o truncado dá 33,33 · 33,33 · 33,34 (na última): «a
// última leva o resto» só vale para Truncado e Igual.
func TestRateioAcumuladoNaoDeixaOCentavoNaUltima(t *testing.T) {
	pesos := []decimal.Decimal{rd("33.67"), rd("33.67"), rd("33.66")}
	got := partesTexto(RatearAcumulado(rd("100.00"), pesos, nil))
	if got != "33.34|33.33|33.33" {
		t.Fatalf("RatearAcumulado = %s; esperava 33.34|33.33|33.33 (o centavo na primeira)", got)
	}
	if got := partesTexto(RatearTruncado(rd("100.00"), pesos)); got != "33.33|33.33|33.34" {
		t.Fatalf("RatearTruncado = %s; esperava 33.33|33.33|33.34 (o centavo na última)", got)
	}
}
