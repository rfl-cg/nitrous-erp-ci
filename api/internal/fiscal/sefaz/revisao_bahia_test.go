package sefaz

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

func TestRevisaoNFCeSTProibida(t *testing.T) {
	for _, codigo := range []string{"10", "30", "51", "70", "101", "201", "202", "203", "90", "900"} {
		t.Run(codigo, func(t *testing.T) {
			n := notaTeste()
			n.Modelo = 65
			n.Emitente.CRT = 3
			n.Itens[0].ICMS = fiscal.ICMS{CST: codigo, Base: "100.00", Aliquota: "20.50", Valor: "20.50", BaseST: "140.00", AliquotaST: "20.50", ValorST: "8.20"}
			if len(codigo) == 3 {
				n.Emitente.CRT = 1
				n.Itens[0].ICMS.CST, n.Itens[0].ICMS.CSOSN = "", codigo
			}
			if _, _, err := GerarXML(n); err == nil {
				t.Fatal("NFC-e aceitou grupo proibido: base 100, ICMS 20,50, base ST 140, ST 8,20")
			} else if codigo == "90" && !strings.Contains(err.Error(), "381") {
				t.Fatal(err)
			} else if codigo == "900" && !strings.Contains(err.Error(), "385") {
				t.Fatal(err)
			}
			if _, err := (fiscal.Simulado{}).Autorizar(context.Background(), n); err == nil {
				t.Fatal("emissor simulado aceitou tributação proibida na NFC-e")
			}
		})
	}
}

func TestRevisaoNFCeOutrosSemST(t *testing.T) {
	for _, crt := range []int{1, 3} {
		n := notaTeste()
		n.Modelo, n.Emitente.CRT = 65, crt
		n.Itens[0].ICMS = fiscal.ICMS{CST: "90", Base: "100.00", Aliquota: "20.50", Valor: "20.50", Reducao: "0.0000"}
		n.Itens[0].Quantidade, n.Itens[0].ValorUnitario, n.Itens[0].ValorTotal = "10.0000", "10.0000000000", "100.00"
		n.Totais.Produtos, n.Totais.Nota, n.Totais.BaseICMS, n.Totais.ICMS = "100.00", "100.00", "100.00", "20.50"
		n.Pagamentos[0].Valor = "100.00"
		if crt == 1 {
			n.Itens[0].ICMS.CST, n.Itens[0].ICMS.CSOSN = "", "900"
		}
		if _, _, err := GerarXML(n); err != nil {
			t.Fatalf("90/900 sem ST: %v", err)
		}
	}
}
