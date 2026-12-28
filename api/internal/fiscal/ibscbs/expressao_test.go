package ibscbs

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestAvaliarExpressoesDaReceita(t *testing.T) {
	v := Vars{"aliquota": d("0.009"), "percentualReducao": d("0.6"), "pRedutorCompraGov": d("0"), "baseCalculo": d("1200"), "aliquotaEfetiva": d("0.0036")}
	casos := []struct{ e, quer string }{
		{"aliquota", "0.009"},
		{"aliquota*(1-percentualReducao)*(1-pRedutorCompraGov/100)", "0.0036"},
		{"baseCalculo*aliquotaEfetiva", "4.32"},
		{"baseCalculo*0.5", "600"},
		{"(baseCalculo-0)*(1-100/100)", "0"},
		{"2.08/100", "0.0208"},
		{"-1+3*2", "5"},
	}
	for _, c := range casos {
		got, err := Avaliar(c.e, v)
		if err != nil || !got.Equal(d(c.quer)) {
			t.Errorf("%s = %v (%v), quer %s", c.e, got, err, c.quer)
		}
	}
	for _, ruim := range []string{"", "1+", "x*2", "(1", "1/0", "1 2"} {
		if _, err := Avaliar(ruim, v); err == nil {
			t.Errorf("%q devia falhar", ruim)
		}
	}
}

func TestArredondamentoHalfEven(t *testing.T) {
	// Meio vai para o par (diferente do Round do shopspring, que arredonda para longe do zero).
	for _, c := range [][2]string{{"0.125", "0.12"}, {"0.135", "0.14"}, {"2.675", "2.68"}, {"0.005", "0.00"}, {"0.015", "0.02"}} {
		if g := ArredondarValor(d(c[0])); !g.Equal(d(c[1])) {
			t.Errorf("ArredondarValor(%s) = %s, quer %s", c[0], g, c[1])
		}
	}
	if g := ArredondarAliquota(d("0.00005")); !g.Equal(d("0")) {
		t.Errorf("0.00005 em 4 casas: %s", g)
	}
	if g := dividir(d("1"), d("3")).Mul(d("3")); g.Sub(d("1")).Abs().GreaterThan(d("1e-30")) {
		t.Errorf("divisão sem precisão: %s", g)
	}
}
