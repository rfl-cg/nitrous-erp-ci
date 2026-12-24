package reserva

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestAviso(t *testing.T) {
	d := decimal.RequireFromString
	um := Excedido{Nome: "Camiseta", Saldo: d("3"), Reservado: d("5"), Disponivel: d("-2")}
	dois := Excedido{Nome: "Boné", Saldo: d("0.5"), Reservado: d("1.25"), Disponivel: d("-0.75")}
	casos := []struct {
		nome string
		ex   []Excedido
		quer string
	}{
		{"nenhum excedido: sem aviso", nil, ""},
		{"lista vazia: sem aviso", []Excedido{}, ""},
		{"um excedido", []Excedido{um}, "Reservado além do estoque: Camiseta (saldo 3, reservado 5)"},
		{"dois excedidos separados por «; »", []Excedido{um, dois},
			"Reservado além do estoque: Camiseta (saldo 3, reservado 5); Boné (saldo 0.5, reservado 1.25)"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := Aviso(c.ex); got != c.quer {
				t.Errorf("Aviso = %q, quer %q", got, c.quer)
			}
		})
	}
}
