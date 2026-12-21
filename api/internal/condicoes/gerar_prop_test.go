package condicoes

import (
	"math/rand"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

// RAT-01: Gerar usa a regra «a última parcela leva o resto» (diferente de fiscal/notas.ratear e relatorios.ratear).
func TestGerar_Propriedades(t *testing.T) {
	r := rand.New(rand.NewSource(20261203))
	emissao := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	ok := 0
	for i := 0; i < 5000; i++ {
		n := 1 + r.Intn(12)
		// percentuais com 2 casas que somam 100 (o último fecha).
		restante := int64(10000)
		c := Cond{}
		for k := 0; k < n; k++ {
			p := restante
			if k < n-1 {
				p = int64(r.Intn(int(restante) + 1))
			}
			restante -= p
			c.Parcelas = append(c.Parcelas, ParcelaCond{Numero: k + 1, Base: BaseEmissao, Dias: 30 * (k + 1), Percentual: decimal.New(p, -2)})
		}
		total := num.RandTotal(r, false).Add(decimal.New(1, -2))
		out, err := Gerar(c, total, emissao)
		if err != nil {
			continue // parcela de valor zero é recusada, por desenho
		}
		ok++
		soma := decimal.Zero
		for k, g := range out {
			if g.Numero != k+1 {
				t.Fatalf("caso %d: ordem quebrada", i)
			}
			if !g.Valor.IsPositive() {
				t.Fatalf("caso %d: parcela %d sem valor", i, k+1)
			}
			if k < n-1 && !g.Valor.Round(2).Equal(g.Valor) {
				t.Fatalf("caso %d: mais de 2 casas", i)
			}
			soma = soma.Add(g.Valor)
		}
		if !soma.Equal(total) {
			t.Fatalf("caso %d: soma %s != total %s", i, soma, total)
		}
	}
	if ok < 1000 {
		t.Fatalf("só %d casos geraram parcelas; o teste não está exercitando a regra", ok)
	}
	// Total zero ou negativo é recusado, sem dividir por zero.
	c := Cond{Parcelas: []ParcelaCond{{Base: BaseEmissao, Percentual: decimal.NewFromInt(100)}}}
	for _, v := range []string{"0", "-5"} {
		if _, err := Gerar(c, decimal.RequireFromString(v), emissao); err == nil {
			t.Fatalf("total %s deveria ser recusado", v)
		}
	}
}
