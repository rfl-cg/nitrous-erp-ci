package relatorios

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func datasAtras(hoje time.Time, dias ...int) []time.Time {
	out := make([]time.Time, len(dias))
	for i, d := range dias {
		out[i] = hoje.AddDate(0, 0, -d)
	}
	return out
}

func TestCicloMediano(t *testing.T) {
	hoje := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	casos := []struct {
		nome  string
		dias  []int
		ciclo float64
		ok    bool
	}{
		{"uma compra", []int{10}, 0, false},
		{"vazio", nil, 0, false},
		{"duas compras: um intervalo só, sem ciclo", []int{60, 30}, 0, false},
		{"três compras", []int{60, 30, 0}, 30, true},
		{"regular", []int{150, 120, 90, 60, 30}, 30, true},
		{"irregular: a mediana ignora a compra fora do ritmo", []int{200, 170, 140, 110, 20}, 30, true},
		{"quantidade par de intervalos faz a média dos dois do meio", []int{150, 100, 90, 40, 20}, 35, true},
		{"mesmo dia conta uma vez", []int{40, 40, 10, 0}, 20, true},
		{"só um dia, várias vendas", []int{5, 5, 5}, 0, false},
		{"desordenado", []int{30, 90, 60}, 30, true},
	}
	for _, c := range casos {
		got, ok := CicloMediano(datasAtras(hoje, c.dias...))
		if ok != c.ok || got != c.ciclo {
			t.Errorf("%s: ciclo %v ok=%v, esperado %v ok=%v", c.nome, got, ok, c.ciclo, c.ok)
		}
	}
	// ciclo mínimo de 1 dia
	if got, _ := CicloMediano(datasAtras(hoje, 2, 1, 0)); got != 1 {
		t.Errorf("ciclo mínimo: %v", got)
	}
}

func TestNivelDeRisco(t *testing.T) {
	casos := []struct {
		dias  int
		ciclo float64
		nivel string
	}{
		{44, 30, ""}, {45, 30, NivelAtencao}, {59, 30, NivelAtencao}, {60, 30, NivelRisco}, {89, 30, NivelRisco},
		{90, 30, NivelPerdido}, {181, 100, NivelPerdido}, {181, 150, NivelPerdido}, {200, 400, NivelPerdido},
		{180, 100, NivelAtencao}, {10, 0, ""}, {0, 30, ""},
	}
	for _, c := range casos {
		if got := NivelDeRisco(c.dias, c.ciclo); got != c.nivel {
			t.Errorf("%d dias, ciclo %v: %q, esperado %q", c.dias, c.ciclo, got, c.nivel)
		}
	}
}

func TestValorEmRisco(t *testing.T) {
	tk := decimal.NewFromInt(100)
	casos := []struct {
		dias  int
		ciclo float64
		valor string
	}{{45, 30, "100.00"}, {60, 30, "200.00"}, {95, 30, "300.00"}, {10, 30, "100.00"}, {50, 0, "0.00"}, {380, 20, "1200.00"}}
	for _, c := range casos {
		if got := ValorEmRisco(tk, c.dias, c.ciclo).StringFixed(2); got != c.valor {
			t.Errorf("%d dias, ciclo %v: %s, esperado %s", c.dias, c.ciclo, got, c.valor)
		}
	}
}
