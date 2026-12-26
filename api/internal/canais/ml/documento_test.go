package ml

import "testing"

// ROB-133: os dados de cobrança mantêm as letras do CNPJ alfanumérico.
func TestDocumentoDaCobrancaML(t *testing.T) {
	casos := []struct{ tipoDoc, informado, doc, tipo string }{
		{"CNPJ", "12.ABC.345/01DE-35", "12ABC34501DE35", "PJ"},
		{"", "12XYZ345000155", "12XYZ345000155", "PJ"},
		{"CNPJ", "11222333000181", "11222333000181", "PJ"},
		{"CPF", "529.982.247-25", "52998224725", "PF"},
		{"", "isento", "", ""},
	}
	for _, c := range casos {
		var cob cobrancaML
		cob.Cobranca.TipoDoc, cob.Cobranca.Doc = c.tipoDoc, c.informado
		if got := cob.paraNeutro(); got.Documento != c.doc || got.Tipo != c.tipo {
			t.Errorf("%q: %q %q, queria %q %q", c.informado, got.Documento, got.Tipo, c.doc, c.tipo)
		}
	}
}
