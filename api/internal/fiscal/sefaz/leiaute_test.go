package sefaz

import (
	"context"
	"strings"
	"testing"
)

func TestValidarAssinadoDizOCampoForaDoLeiaute(t *testing.T) {
	c := &Cliente{}
	cert := certificadoTeste(t)
	assinar := func(descricao string) []byte {
		n := notaTeste()
		n.Itens[0].Descricao = descricao
		xml, _, err := GerarXML(n)
		if err != nil {
			t.Fatal(err)
		}
		if xml, err = cert.Assinar(xml, "infNFe"); err != nil {
			t.Fatal(err)
		}
		return xml
	}
	if err := c.ValidarAssinado(context.Background(), assinar("Móvel de canto")); err != nil {
		t.Fatalf("nota válida recusada: %v", err)
	}
	err := c.ValidarAssinado(context.Background(), assinar("Móvel №1"))
	if err == nil || !strings.Contains(err.Error(), "descrição do item 1") {
		t.Fatalf("recusa sem dizer o campo: %v", err)
	}
}
