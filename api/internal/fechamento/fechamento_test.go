package fechamento

import (
	"slices"
	"testing"
)

func TestAreaValida(t *testing.T) {
	casos := []struct {
		area Area
		quer bool
	}{
		{Vendas, true}, {Compras, true}, {Financeiro, true}, {Estoque, true},
		{Area(""), false}, {Area("fiscal"), false}, {Area("Vendas"), false}, {Area(" vendas"), false},
	}
	for _, c := range casos {
		if got := c.area.valida(); got != c.quer {
			t.Errorf("Area(%q).valida() = %v, quer %v", string(c.area), got, c.quer)
		}
	}
}

func TestAreaRotulo(t *testing.T) {
	casos := []struct {
		area Area
		quer string
	}{
		{Vendas, "as vendas"},
		{Compras, "as compras"},
		{Financeiro, "os lançamentos financeiros"},
		{Estoque, "o estoque"},
		{Area("qualquer"), "o estoque"}, // a quarta é o padrão
	}
	for _, c := range casos {
		if got := c.area.rotulo(); got != c.quer {
			t.Errorf("Area(%q).rotulo() = %q, quer %q", string(c.area), got, c.quer)
		}
	}
}

func TestAreasDevolveCopia(t *testing.T) {
	quer := []Area{Vendas, Compras, Financeiro, Estoque}
	a := Areas()
	if !slices.Equal(a, quer) {
		t.Fatalf("Areas() = %v, quer %v", a, quer)
	}
	a[0] = Area("alterada")
	if b := Areas(); !slices.Equal(b, quer) {
		t.Errorf("mexer no resultado mudou a próxima chamada: %v, quer %v", b, quer)
	}
	if !slices.Equal(areas, quer) {
		t.Errorf("a lista interna foi alterada: %v", areas)
	}
}
