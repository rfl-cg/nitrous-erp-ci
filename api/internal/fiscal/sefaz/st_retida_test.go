package sefaz

import (
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

// O grupo de ST retida (60/500) é opcional: sem os valores da aquisição ele sai omitido; informado, sai completo.
func TestXMLSTRetidaOpcional(t *testing.T) {
	for _, cod := range []string{"500", "60"} {
		for _, informada := range []bool{false, true} {
			n := notaTeste()
			if cod == "500" {
				n.Itens[0].ICMS = fiscal.ICMS{CSOSN: cod}
			} else {
				n.Emitente.CRT = 3
				n.Itens[0].ICMS = fiscal.ICMS{CST: cod}
			}
			if informada {
				n.Itens[0].ICMS.BaseSTRetida, n.Itens[0].ICMS.AliquotaST, n.Itens[0].ICMS.ValorSTRetido, n.Itens[0].ICMS.ValorSubstituto = "10.00", "18.0000", "1.80", "0.00"
			}
			b, _, err := GerarXML(n)
			if err != nil {
				t.Fatal(cod, err)
			}
			for _, tag := range []string{"vBCSTRet", "pST", "vICMSSubstituto", "vICMSSTRet"} {
				if got := strings.Contains(string(b), "<"+tag+">"); got != informada {
					t.Fatalf("%s informada=%v: <%s> presente=%v\n%s", cod, informada, tag, got, b)
				}
			}
		}
	}
}
