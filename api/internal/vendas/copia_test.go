package vendas

import (
	"testing"

	"github.com/shopspring/decimal"
)

// telas-56: se o total da cópia mudou (promoção), as parcelas copiadas seguem a proporção e somam o total.
func TestRatearNoTotal(t *testing.T) {
	ps := []ParcelaPedidoInput{{Valor: "60.00"}, {Valor: "40.00"}}
	ratearNoTotal(ps, decimal.RequireFromString("90"))
	if ps[0].Valor != "54.00" || ps[1].Valor != "36.00" {
		t.Fatalf("rateio: %v", ps)
	}
	ratearNoTotal(ps, decimal.RequireFromString("90"))
	if ps[0].Valor != "54.00" {
		t.Fatalf("mesmo total não muda: %v", ps)
	}
}
