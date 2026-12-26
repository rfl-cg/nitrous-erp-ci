package nfexml

import (
	"os"
	"strings"
	"testing"
)

const chaveTeste = "35261112345678000195550010000001231123456788"

func exemplo(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../testdata/nfe_compra.xml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLerNfeProc(t *testing.T) {
	l, err := Ler(exemplo(t))
	if err != nil {
		t.Fatal(err)
	}
	inf := l.NFe.InfNFe
	if l.Raiz != "nfeProc" || inf.ID != "NFe"+chaveTeste || l.NFe.Chave() != chaveTeste {
		t.Fatalf("raiz/id/chave: %q %q %q", l.Raiz, inf.ID, l.NFe.Chave())
	}
	if inf.Ide.NNF != "123" || inf.Emit.CNPJ != "12345678000195" || inf.Emit.XNome != "EMPRESA DE TESTE" || len(inf.Det) != 1 || inf.Det[0].NItem != "1" {
		t.Fatalf("campos da nota: %+v", inf)
	}
	if !l.TemProc || l.Protocolo != "135000000000001" || l.ChaveProtocolo != chaveTeste || l.CStat != 100 || l.ErroProtocolo != nil {
		t.Fatalf("protocolo: %+v", l)
	}
	// o texto do grupo de imposto fica à mão de quem soma tags (entrada de compra) e o subgrupo já lido, de quem lê o CSOSN (contador)
	d := inf.Det[0].Imposto
	if !strings.Contains(string(d.Inner), "ICMSSN102") || !strings.Contains(string(d.ICMS.Inner), "CSOSN") ||
		len(d.ICMS.Grupos) != 1 || d.ICMS.Grupos[0].CSOSN != "102" || d.ICMS.Grupos[0].Orig != "0" {
		t.Fatalf("imposto: %+v", d)
	}
}

func TestLerNFeSolta(t *testing.T) {
	xml := `<NFe><infNFe Id="NFe` + chaveTeste + `"><ide><nNF>0042</nNF></ide></infNFe></NFe>`
	l, err := Ler([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	// o nNF volta como o XML o escreveu: a entrada de compra mostra «0042», não 42
	if l.Raiz != "NFe" || l.TemProc || l.Protocolo != "" || l.NFe.InfNFe.Ide.NNF != "0042" {
		t.Fatalf("NFe solta: %+v", l)
	}
}

func TestLerComNamespaceComentarioECDATA(t *testing.T) {
	xml := `<?xml version="1.0"?><!-- c --><NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe` + chaveTeste + `">` +
		`<emit><xNome>Casa <!--x-->do <![CDATA[Pão]]></xNome><CNPJ>12<!--x-->345678000195</CNPJ></emit></infNFe></NFe>`
	l, err := Ler([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	if e := l.NFe.InfNFe.Emit; e.XNome != "Casa do Pão" || e.CNPJ != "12345678000195" {
		t.Fatalf("texto dividido por comentário/CDATA: %+v", e)
	}
}

func TestLerNaoDecideSeOXMLPresta(t *testing.T) {
	// cada pacote aplica a própria regra: Ler só lê
	for nome, xml := range map[string]string{
		"raiz errada":    `<outra><infNFe Id="x"/></outra>`,
		"sem infNFe":     `<NFe></NFe>`,
		"sem identidade": `<nfeProc><NFe><infNFe/></NFe></nfeProc>`,
	} {
		l, err := Ler([]byte(xml))
		if err != nil {
			t.Errorf("%s: %v", nome, err)
		}
		if nome == "raiz errada" && (l.Raiz != "outra" || l.NFe.InfNFe.ID != "x") {
			t.Errorf("%s: a raiz desconhecida é lida como NFe (leniência do contador): %+v", nome, l)
		}
		if nome != "raiz errada" && l.NFe.InfNFe.ID != "" {
			t.Errorf("%s: %+v", nome, l)
		}
	}
}

func TestLerErros(t *testing.T) {
	ok := string(exemplo(t))
	for nome, xml := range map[string]string{
		"vazio":     ``,
		"só texto":  `isto não é XML`,
		"truncado":  ok[:len(ok)/2],
		"charset":   `<?xml version="1.0" encoding="ISO-8859-1"?><NFe/>`,
		"sem raiz":  `<?xml version="1.0"?><!-- só comentário -->`,
		"mal-feito": `<NFe><infNFe></NFe>`,
	} {
		if _, err := Ler([]byte(xml)); err == nil {
			t.Errorf("%s: esperava erro", nome)
		}
	}
}

func TestLerProtocoloComNumeroInvalido(t *testing.T) {
	// o protocolo com cStat que não é número não derruba a leitura da nota (entrada de compra), mas a importação o recusa
	xml := strings.Replace(string(exemplo(t)), "<cStat>100</cStat>", "<cStat>cem</cStat>", 1)
	l, err := Ler([]byte(xml))
	if err != nil || l.ErroProtocolo == nil || l.NFe.InfNFe.ID == "" {
		t.Fatalf("err=%v erroProtocolo=%v id=%q", err, l.ErroProtocolo, l.NFe.InfNFe.ID)
	}
}

func TestInt(t *testing.T) {
	for texto, esperado := range map[string]int{"": 0, "55": 55, " 7 ": 7, "007": 7, "-1": -1} {
		if n, err := Int(texto); err != nil || n != esperado {
			t.Errorf("Int(%q) = %d, %v", texto, n, err)
		}
	}
	for _, texto := range []string{"abc", "1.5", " ", "99999999999999999999"} {
		if _, err := Int(texto); err == nil {
			t.Errorf("Int(%q) devia recusar", texto)
		}
		if _, err := Int64(texto); err == nil {
			t.Errorf("Int64(%q) devia recusar", texto)
		}
	}
}
