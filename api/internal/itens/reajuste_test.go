package itens

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
)

func TestReajusteArredondamentoFinal(t *testing.T) {
	casos := []struct{ modo, entrada, esperado string }{
		{"nenhum", "16.50", "16.50"},
		{"", "16.37", "16.37"},
		{"90", "16.50", "16.90"}, // 15,90 está a 0,60; 16,90 a 0,40
		{"90", "16.39", "15.90"}, // 15,90 a 0,49; 16,90 a 0,51
		{"90", "16.40", "16.90"}, // no meio, sobe
		{"00", "16.50", "17.00"},
		{"00", "16.49", "16.00"},
		{"50", "16.20", "16.50"},
		{"99", "16.20", "15.99"},
		{"99", "16.60", "16.99"},
		{"90", "0.30", "0.30"}, // daria zero ou menos: fica como está
	}
	for _, c := range casos {
		got := arredondarFinal(decimal.RequireFromString(c.entrada), c.modo)
		if !got.Equal(decimal.RequireFromString(c.esperado)) {
			t.Errorf("arredondar(%s, %q) = %s, esperava %s", c.entrada, c.modo, got, c.esperado)
		}
	}
}

func TestReajusteNovoValor(t *testing.T) {
	r := RegraReajuste{Modo: "percentual", Arredondar: "90"}
	if got := r.novoValor(decimal.RequireFromString("15.00"), 2, true, decimal.NewFromInt(10), decimal.Zero); !got.Equal(decimal.RequireFromString("16.90")) {
		t.Errorf("+10%% sobre 15,00 arredondado em ,90 = %s", got)
	}
	// o custo não ganha arredondamento final
	if got := r.novoValor(decimal.RequireFromString("15.00"), 2, false, decimal.NewFromInt(10), decimal.Zero); !got.Equal(decimal.RequireFromString("16.50")) {
		t.Errorf("+10%% sobre o custo 15,00 = %s", got)
	}
	v := RegraReajuste{Modo: "valor"}
	if got := v.novoValor(decimal.RequireFromString("10.00"), 2, true, decimal.Zero, decimal.RequireFromString("-1.5")); !got.Equal(decimal.RequireFromString("8.50")) {
		t.Errorf("-1,50 sobre 10,00 = %s", got)
	}
	// centavos exatos, sem erro de ponto flutuante
	if got := r.novoValor(decimal.RequireFromString("0.10"), 2, true, decimal.RequireFromString("0.1"), decimal.Zero); got.Exponent() < -2 {
		t.Errorf("mais de 2 casas: %s", got)
	}
}

// Item editado no meio do reajuste: a versão otimista (O-06) recusa e o item é pulado, não derruba o lote.
func TestReajusteMotivoDePulo(t *testing.T) {
	esperada := time.Now()
	edit := edicao.Conferir(&esperada, esperada.Add(time.Second))
	m, ok := motivoDePulo(edit)
	if !ok || m == "" {
		t.Fatalf("versão desatualizada deveria pular o item: %q %v", m, ok)
	}
	if _, ok := motivoDePulo(apperr.InvalidMsg("x")); !ok {
		t.Fatal("erro de validação do item deveria pular o item")
	}
	if _, ok := motivoDePulo(erroDeBanco{}); ok {
		t.Fatal("erro de infraestrutura precisa parar tudo")
	}
}

type erroDeBanco struct{}

func (erroDeBanco) Error() string { return "falha do banco" }
