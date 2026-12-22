package flex

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// A regra de gasto do flex (CRM-G11) não mudou ao passar para platform/livro: barra só consumo que cresce e só quando o saldo não
// cobre o gasto líquido; saldo que já estava negativo por ajuste não barra pedido que não gasta mais.
func TestInsuficiente(t *testing.T) {
	casos := []struct {
		nome                           string
		saldo, verba, credito, consumo string
		quer                           bool
	}{
		{"cobre exatamente", "10", "0", "0", "10", false},
		{"falta um centavo", "10", "0", "0", "10.01", true},
		{"verba do mesmo pedido paga o desconto", "0", "6", "0", "5", false},
		{"crédito do mesmo pedido paga o desconto", "0", "0", "5", "5", false},
		{"sem consumo novo nunca barra", "-3", "0", "0", "0", false},
		{"consumo que diminui nunca barra", "-3", "0", "0", "-2", false},
		{"saldo negativo e consumo novo barra", "-1", "0", "0", "0.01", true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := insuficiente(d(c.saldo), d(c.verba), d(c.credito), d(c.consumo)); got != c.quer {
				t.Fatalf("insuficiente(%s, %s, %s, %s) = %v, queria %v", c.saldo, c.verba, c.credito, c.consumo, got, c.quer)
			}
		})
	}
}

func TestDeltas(t *testing.T) {
	av := Avaliacao{Alvo: Alvo{Verba: d("10"), Credito: d("2"), Consumo: d("4")}, Existente: Alvo{Verba: d("7"), Credito: d("2"), Consumo: d("9")}}
	v, c, k := deltas(av)
	if !v.Equal(d("3")) || !c.IsZero() || !k.Equal(d("-5")) {
		t.Fatalf("deltas = %s, %s, %s", v, c, k)
	}
}
