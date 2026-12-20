package notas

import (
	"strings"
	"testing"
)

// X-52 (revisão): o destinatário com CPF ou idEstrangeiro não pode herdar o CNPJ da transportadora ou de autXML.
func TestResumoDoProcNFeDestinatarioSoDentroDeDest(t *testing.T) {
	chave := strings.Repeat("1", 44)
	casos := map[string]struct{ xml, dest string }{
		"cpf":      {`<infNFe Id="NFe` + chave + `"><dest><CPF>12345678909</CPF></dest><transp><transporta><CNPJ>11222333000181</CNPJ></transporta></transp>`, ""},
		"exterior": {`<infNFe Id="NFe` + chave + `"><dest><idEstrangeiro>X1</idEstrangeiro></dest><autXML><CNPJ>11222333000181</CNPJ></autXML>`, ""},
		"cnpj":     {`<infNFe Id="NFe` + chave + `"><dest><xNome>A</xNome><CNPJ>99888777000166</CNPJ></dest><autXML><CNPJ>11222333000181</CNPJ></autXML>`, "99888777000166"},
	}
	for nome, c := range casos {
		if _, dest := resumoDoProcNFe([]byte(c.xml)); dest != c.dest {
			t.Errorf("%s: destinatário %q, esperado %q", nome, dest, c.dest)
		}
	}
}

func TestLimparXMLDistribuido(t *testing.T) {
	got := string(limparXMLDistribuido([]byte("<a>x\x00y\xff\xfez</a>")))
	if got != "<a>xyz</a>" {
		t.Fatalf("XML não foi saneado: %q", got)
	}
}
