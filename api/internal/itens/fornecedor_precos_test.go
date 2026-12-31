package itens

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func dd(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestLiquidoEMelhorPreco(t *testing.T) {
	desc := dd("10")
	if l := Liquido(dd("3.50"), &desc); !l.Equal(dd("3.15")) {
		t.Fatalf("líquido: %s", l)
	}
	if l := Liquido(dd("3.50"), nil); !l.Equal(dd("3.5")) {
		t.Fatalf("sem desconto: %s", l)
	}
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	p3, p5 := 3, 5
	cands := []PrecoVigente{
		{FornecedorID: a, Nome: "A", Liquido: dd("3.15"), QtdMinima: dd("24"), PrazoDias: &p5, ComDados: true},
		{FornecedorID: b, Nome: "B", Liquido: dd("3.00"), QtdMinima: dd("40"), PrazoDias: &p3, ComDados: true},
		{FornecedorID: c, Nome: "C", Liquido: dd("3.15"), QtdMinima: dd("0"), PrazoDias: &p3, ComDados: true},
	}
	// 28 unidades: B não atende a quantidade mínima (40); A e C empatam em 3,15
	if m := MelhorPreco(cands, dd("28"), nil); m == nil || m.FornecedorID != c {
		t.Fatalf("empate sem padrão cai no menor prazo: %+v", m)
	}
	if m := MelhorPreco(cands, dd("28"), &a); m == nil || m.FornecedorID != a {
		t.Fatalf("empate cai no padrão: %+v", m)
	}
	// 40 unidades: B atende e é o mais barato
	if m := MelhorPreco(cands, dd("40"), &a); m == nil || m.FornecedorID != b {
		t.Fatalf("menor líquido: %+v", m)
	}
	// ninguém atende
	if m := MelhorPreco(cands[:2], dd("10"), nil); m != nil {
		t.Fatalf("quantidade menor que todos os mínimos: %+v", m)
	}
	if m := MelhorPreco(nil, dd("10"), nil); m != nil {
		t.Fatal("sem candidatos")
	}
	// sem vigência nem desconto (ComDados falso) só o padrão concorre: o mais barato sem dados não tira o lugar dele
	d := uuid.New()
	sem := []PrecoVigente{
		{FornecedorID: a, Nome: "A", Liquido: dd("4.00")},
		{FornecedorID: d, Nome: "D", Liquido: dd("2.00")},
	}
	if m := MelhorPreco(sem, dd("1"), &a); m == nil || m.FornecedorID != a {
		t.Fatalf("sem dados o padrão fica: %+v", m)
	}
	if m := MelhorPreco(sem, dd("1"), nil); m != nil {
		t.Fatalf("sem padrão e sem dados ninguém concorre: %+v", m)
	}
}
