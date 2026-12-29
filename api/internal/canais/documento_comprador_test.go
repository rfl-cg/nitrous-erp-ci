package canais

import (
	"strings"
	"testing"
)

// ROB-133: o documento com que o comprador entra no cadastro (ou o aviso da pendência, sem cadastrar documento de outro).
func TestDocumentoParaCadastro(t *testing.T) {
	casos := []struct{ nome, informado, doc, aviso string }{
		{"CPF", "529.982.247-25", "52998224725", ""},
		{"CNPJ numérico", "11.222.333/0001-81", "11222333000181", ""},
		{"CNPJ com letras", "12.ABC.345/01DE-35", "12ABC34501DE35", ""},
		{"CNPJ com 3 letras", "12.XYZ.345/0001-55", "12XYZ345000155", ""},
		{"CNPJ com letras e dígito errado", "12.ABC.345/01DE-36", "", "inválido"},
		{"CPF com dígito errado", "529.982.247-24", "", "inválido"},
		{"lixo", "123abc", "", "inválido"},
		{"vazio", "", "", "não informou"},
		{"sem número", "isento", "", "não informou"},
	}
	for _, c := range casos {
		doc, aviso := documentoParaCadastro(c.informado)
		if doc != c.doc || (c.aviso == "") != (aviso == "") || !strings.Contains(aviso, c.aviso) {
			t.Errorf("%s: documentoParaCadastro(%q) = %q, %q", c.nome, c.informado, doc, aviso)
		}
	}
}
