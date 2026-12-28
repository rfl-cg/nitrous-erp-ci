package cadastros

import "testing"

// ROB-132: o cadastro grava e a conferência de repetido do cadastro de campo procura a mesma forma do documento.
func TestDocumentoDoCadastro(t *testing.T) {
	for _, c := range []struct{ tipo, in, quer string }{
		{"PJ", "12.AHD.345/0001-98", "12AHD345000198"},
		{"PJ", " 12.ahd.345/0001-98 ", "12AHD345000198"},
		{"PJ", "04.221.987/0001-25", "04221987000125"},
		{"PF", "123.456.789-09", "12345678909"},
		{"PF", "123.456.789-09a", "12345678909"}, // letra escondida pela máscara do CPF
		{"PF", "", ""},
		{"EX", " AB-12.345 ", "AB-12.345"},
	} {
		if got := documentoDoCadastro(c.tipo, c.in); got != c.quer {
			t.Errorf("documentoDoCadastro(%q, %q) = %q, queria %q", c.tipo, c.in, got, c.quer)
		}
	}
}
