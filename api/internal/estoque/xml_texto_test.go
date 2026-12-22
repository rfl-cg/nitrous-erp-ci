package estoque

import (
	"os"
	"strings"
	"testing"
)

// A C14N da assinatura ignora comentários e junta CDATA ao texto: o valor lido precisa ser o mesmo que a assinatura cobre.
func TestSomaTagsTextoDividido(t *testing.T) {
	for nome, trecho := range map[string]string{
		"comentario": `<IPI><IPITrib><vIPI>10<!--x-->5</vIPI></IPITrib></IPI>`,
		"cdata":      `<IPI><IPITrib><vIPI><![CDATA[10]]>5</vIPI></IPITrib></IPI>`,
	} {
		if v := somaTags([]byte(trecho), "vIPI"); v.String() != "105" {
			t.Errorf("%s: esperava 105, veio %s", nome, v)
		}
	}
	if v := somaTags([]byte(`<a><vST>1.5</vST><x><vST>2<!--y-->0</vST></x></a>`), "vST"); v.String() != "21.5" {
		t.Errorf("esperava 21.5, veio %s", v)
	}
}

// DUP-231: o nNF vai como o XML o escreve (a compra mostra «0123») e o nItem que não é número continua recusado.
func TestLerNFeCompraNNFENItem(t *testing.T) {
	b, err := os.ReadFile("../fiscal/testdata/nfe_compra.xml")
	if err != nil {
		t.Fatal(err)
	}
	ok := string(b)
	n, err := lerNFeCompra([]byte(strings.Replace(ok, "<nNF>123</nNF>", "<nNF>0123</nNF>", 1)))
	if err != nil || n.InfNFe.Ide.NNF != "0123" {
		t.Fatalf("nNF: %q %v", n.InfNFe.Ide.NNF, err)
	}
	if _, err := lerNFeCompra([]byte(strings.Replace(ok, `nItem="1"`, `nItem="um"`, 1))); err == nil {
		t.Fatal("nItem que não é número devia ser recusado")
	}
	if _, err := lerNFeCompra([]byte(`<outra><infNFe Id="NFe1"/></outra>`)); err == nil {
		t.Fatal("raiz que não é nfeProc nem NFe devia ser recusada")
	}
}
