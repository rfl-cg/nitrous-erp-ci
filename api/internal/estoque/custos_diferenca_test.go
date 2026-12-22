package estoque

import (
	"testing"

	"github.com/shopspring/decimal"
)

func decs(ss ...string) []decimal.Decimal {
	out := make([]decimal.Decimal, len(ss))
	for i, s := range ss {
		out[i] = decimal.RequireFromString(s)
	}
	return out
}

// diferencaPct: a maior diferença (em %) das outras lojas contra a primeira, e se há alguma diferença.
func TestDiferencaPct(t *testing.T) {
	casos := []struct {
		nome   string
		custos []decimal.Decimal
		pct    string
		dif    bool
	}{
		{"sem lojas", nil, "", false},
		{"uma loja só", decs("10"), "", false},
		{"duas lojas com custos iguais", decs("10", "10"), "", false},
		{"três lojas com custos iguais (escala diferente)", decs("10", "10.00", "10.0"), "", false},
		{"outra loja mais cara", decs("10", "12"), "20.0", true},
		{"outra loja mais barata: o sinal fica", decs("10", "8"), "-20.0", true},
		{"vale a maior diferença em módulo, com o sinal dela", decs("10", "12", "5"), "-50.0", true},
		{"a maior é a mais cara", decs("10", "10", "15"), "50.0", true},
		{"empate em módulo fica com a primeira que apareceu", decs("10", "11", "9"), "10.0", true},
		{"empate em módulo, ordem trocada", decs("10", "9", "11"), "-10.0", true},
		{"arredonda a 1 casa", decs("3", "4"), "33.3", true},
		{"diferença mínima aparece como 0,0 mas há diferença", decs("1000", "1000.01"), "0.0", true},
		{"primeira loja zerada: sem percentual, mas há diferença", decs("0", "5"), "", true},
		{"primeira loja zerada e as outras também", decs("0", "0"), "", false},
		{"primeira loja com custo negativo: sem percentual", decs("-3", "4"), "", true},
		{"primeira loja zerada com várias", decs("0", "0", "7"), "", true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			pct, dif := diferencaPct(c.custos)
			if pct != c.pct || dif != c.dif {
				t.Fatalf("diferencaPct(%v) = (%q, %v); quer (%q, %v)", c.custos, pct, dif, c.pct, c.dif)
			}
		})
	}
}

// A conta não depende de quantas lojas vêm depois: só a primeira é a referência.
func TestDiferencaPctReferenciaEhAPrimeira(t *testing.T) {
	a, _ := diferencaPct(decs("10", "20"))
	b, _ := diferencaPct(decs("20", "10"))
	if a != "100.0" || b != "-50.0" {
		t.Fatalf("10→20 deu %q e 20→10 deu %q; quer 100.0 e -50.0", a, b)
	}
}
