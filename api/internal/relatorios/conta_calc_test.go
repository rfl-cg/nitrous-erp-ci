package relatorios

import (
	"testing"

	"github.com/shopspring/decimal"
)

// A «Conta da venda» do pedido e a simulação por item usam a mesma conta: o preço mínimo sem prejuízo do LX-02
// (custo × (1 − Σ%agregado) ÷ (1 − Σ%preço − Σ%agregado − comissão)) é precoParaMargem com margem zero.
func TestPrecoParaMargem(t *testing.T) {
	d := decimal.RequireFromString
	min, ok := precoParaMargem(d("12"), d("13"), d("5"), decimal.Zero) // 12 × 0,95 ÷ (1 − 0,13 − 0,05) = 13,9024
	if !ok || min.RoundCeil(2).String() != "13.91" {
		t.Fatalf("mínimo: %s %v", min, ok)
	}
	// com margem de 10%: custo × (1 − pa) ÷ (1 − pp − pa − m); a sobra nesse preço é 10% dele
	p, ok := precoParaMargem(d("12"), d("10"), d("5"), d("10"))
	if !ok || p.StringFixed(2) != "15.20" {
		t.Fatalf("com margem: %s %v", p, ok)
	}
	sai := p.Mul(d("10")).Div(d("100")).Add(p.Sub(d("12")).Mul(d("5")).Div(d("100")))
	if sobra := p.Sub(d("12")).Sub(sai); sobra.Div(p).Mul(d("100")).StringFixed(2) != "10.00" {
		t.Fatalf("a sobra no preço da margem não fecha: %s", sobra)
	}
	// sem custo, ou com percentuais que consomem tudo, não há preço
	if _, ok := precoParaMargem(decimal.Zero, d("10"), decimal.Zero, decimal.Zero); ok {
		t.Fatal("sem custo não tem mínimo")
	}
	if _, ok := precoParaMargem(d("12"), d("60"), d("20"), d("20")); ok {
		t.Fatal("percentuais que somam 100% não deixam preço")
	}
}
