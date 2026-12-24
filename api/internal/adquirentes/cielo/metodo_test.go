package cielo

import (
	"testing"

	"nitrous/api/internal/adquirentes"
)

// TEST-100: metodoDe traduz os códigos do arquivo da Cielo; o desconhecido devolve vazio (a venda fica sem método).
func TestMetodoDe(t *testing.T) {
	for _, c := range []struct{ nome, lanc, tipo, produto, esperado string }{
		{"tipo 001 é débito", "", "001", "", adquirentes.Debito},
		{"tipo 002 é crédito", "", "002", "", adquirentes.Credito},
		{"tipo 003 é crédito parcelado", "", "003", "", adquirentes.Credito},
		{"lançamento débito sem tipo", lancDebito, "", "", adquirentes.Debito},
		{"lançamento crédito sem tipo", lancCredito, "", "", adquirentes.Credito},
		{"lançamento parcelado sem tipo", lancParcelado, "", "", adquirentes.Credito},
		{"o tipo vale mais que o lançamento", lancCredito, "001", "", adquirentes.Debito},
		{"voucher vale mais que tudo", lancCredito, "002", "045", adquirentes.Voucher},
		{"voucher 207", "", "", "207", adquirentes.Voucher},
		{"produto fora da tabela V não é voucher", "", "002", "999", adquirentes.Credito},
		{"tudo vazio", "", "", "", ""},
		{"tipo e lançamento desconhecidos", "99", "009", "", ""},
		{"tipo com espaço não casa", "", " 001", "", ""},
	} {
		if got := metodoDe(c.lanc, c.tipo, c.produto); got != c.esperado {
			t.Errorf("%s: metodoDe(%q,%q,%q) = %q, esperava %q", c.nome, c.lanc, c.tipo, c.produto, got, c.esperado)
		}
	}
}
