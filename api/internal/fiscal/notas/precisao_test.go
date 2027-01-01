package notas

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestValorUnitarioFiscalPreservaPrecisao(t *testing.T) {
	for _, c := range []struct{ entrada, esperado string }{
		{"12.34", "12.340000"},
		{"12.3456789012", "12.3456789012"},
		{"12.34567890124", "12.3456789012"},
	} {
		if got := valorUnitarioFiscal(decimal.RequireFromString(c.entrada), 6); got != c.esperado {
			t.Errorf("%s: obtido %s, esperado %s", c.entrada, got, c.esperado)
		}
	}
}

func TestUnitarioParaQuantidadeFiscalMantemTotalDoItem(t *testing.T) {
	bruta, vu := decimal.RequireFromString("1.23456"), decimal.RequireFromString("8.1")
	qtd := bruta.Round(4)
	novo := unitarioParaQuantidadeFiscal(bruta, qtd, vu)
	if esperado := bruta.Mul(vu).Round(2); !qtd.Mul(novo).Round(2).Equal(esperado) {
		t.Errorf("total %s, esperado %s (vUnCom %s)", qtd.Mul(novo).Round(2), esperado, novo)
	}
	if got := unitarioParaQuantidadeFiscal(qtd, qtd, vu); !got.Equal(vu) {
		t.Errorf("até 4 casas não pode mudar o valor unitário: %s", got)
	}
}
