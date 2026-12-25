package nuvemshop

import "testing"

// ROB-133: o contact_identification com letras é CNPJ (PJ), não um CPF cortado.
func TestDocumentoDoCompradorNuvemshop(t *testing.T) {
	casos := []struct{ informado, doc, tipo string }{
		{"12.ABC.345/01DE-35", "12ABC34501DE35", "PJ"},
		{"12.XYZ.345/0001-55", "12XYZ345000155", "PJ"},
		{"11222333000181", "11222333000181", "PJ"},
		{"529.982.247-25", "52998224725", "PF"},
		{"não informado", "", ""},
	}
	for _, c := range casos {
		got := pedidoNuvem{Documento: c.informado}.paraNeutro(true).Cliente
		if got.Documento != c.doc || got.Tipo != c.tipo {
			t.Errorf("%q: %q %q, queria %q %q", c.informado, got.Documento, got.Tipo, c.doc, c.tipo)
		}
	}
}
