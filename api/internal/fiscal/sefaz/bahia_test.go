package sefaz

import (
	"context"
	"fmt"
	"github.com/beevik/etree"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/xmlfiscal"
	"testing"
)

// Valores em reais com duas casas; todas as asser??es s?o exatas em centavos.
func TestBahiaXMLRegimes(t *testing.T) {
	exigeXMLLint(t)
	cert := certificadoTeste(t)
	for _, codigo := range []string{"00", "10", "20", "40", "41", "51", "60", "70", "90", "101", "102", "103", "201", "202", "500", "900"} {
		for _, modelo := range []int{55, 65} {
			t.Run(fmt.Sprintf("%s/%d", codigo, modelo), func(t *testing.T) {
				n := notaTeste()
				n.UF = "BA"
				n.CodigoMunicipio = "2927408"
				n.Emitente.Endereco.UF = "BA"
				n.Emitente.Endereco.CodigoMunicipio = "2927408"
				n.Modelo = modelo
				ic := fiscal.ICMS{CST: codigo, Base: "10.00", Aliquota: "20.5000", Valor: "2.05", Reducao: "0.0000", BaseST: "14.00", AliquotaST: "20.5000", ValorST: "0.82", MVA: "40.0000", BaseSTRetida: "10.00", ValorSTRetido: "2.05", ValorSubstituto: "0.00", AliquotaCredito: "1.0000", Credito: "0.10", ValorOperacao: "2.05", Diferimento: "50.0000", ValorDiferido: "1.03"}
				n.Emitente.CRT = 3
				if len(codigo) == 3 {
					ic.CST = ""
					ic.CSOSN = codigo
					n.Emitente.CRT = 1
				}
				if codigo == "51" {
					ic.Valor = "1.02"
				}
				n.Itens[0].ICMS = ic
				if codigo == "00" {
					n.Itens[0].ICMS.BaseFCP = "10.00"
					n.Itens[0].ICMS.AliquotaFCP = "2.0000"
					n.Itens[0].ICMS.ValorFCP = "0.20"
					n.Totais.FCP = "0.20"
				}
				switch codigo {
				case "00", "10", "20", "51", "70", "90", "900":
					n.Totais.BaseICMS = ic.Base
					n.Totais.ICMS = ic.Valor
				}
				switch codigo {
				case "10", "70", "90", "201", "202", "900":
					n.Totais.BaseST = ic.BaseST
					n.Totais.ST = ic.ValorST
					n.Totais.Nota = decimal.RequireFromString("10").Add(decimal.RequireFromString(ic.ValorST)).StringFixed(2)
				}
				n.Pagamentos[0].Valor = n.Totais.Nota
				n.Itens[0].PIS = fiscal.Contribuicao{CST: "01", Base: "10.00", Aliquota: "1.6500", Valor: "0.17"}
				n.Itens[0].COFINS = fiscal.Contribuicao{CST: "01", Base: "10.00", Aliquota: "7.6000", Valor: "0.76"}
				n.Totais.PIS = "0.17"
				n.Totais.COFINS = "0.76"
				b, _, err := GerarXML(n)
				if modelo == 65 && (codigo == "10" || codigo == "51" || codigo == "70" || codigo == "90" || codigo == "101" || codigo == "201" || codigo == "202" || codigo == "900") {
					if err == nil {
						t.Fatal("NFC-e aceitou grupo proibido pelo MOC")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				b, err = cert.Assinar(b, "infNFe")
				if err != nil {
					t.Fatal(err)
				}
				if err = xmlfiscal.ValidarXSD(context.Background(), "schemas", "", "nfe_v4.00.xsd", b); err != nil {
					t.Fatalf("%s: %v", b, err)
				}
				d := etree.NewDocument()
				_ = d.ReadFromBytes(b)
				for tag, want := range map[string]string{"vPIS": "0.17", "vCOFINS": "0.76", "vNF": n.Totais.Nota, "vBC": defaultZero(n.Totais.BaseICMS), "vICMS": defaultZero(n.Totais.ICMS)} {
					if got := d.FindElement("//total/ICMSTot/" + tag); got == nil || got.Text() != want {
						t.Fatalf("total %s: %v", tag, got)
					}
				}
				r, err := (fiscal.Simulado{}).Autorizar(context.Background(), n)
				if err != nil || !r.Autorizada() {
					t.Fatal(r, err)
				}
			})
		}
	}
}

func defaultZero(s string) string {
	if s == "" {
		return "0.00"
	}
	return s
}

func TestBahiaInterestadualFCP(t *testing.T) {
	exigeXMLLint(t)
	cert := certificadoTeste(t)
	for _, indicador := range []int{1, 9} {
		n := notaTeste()
		n.UF = "BA"
		n.CodigoMunicipio = "2927408"
		n.Emitente.Endereco.UF = "BA"
		n.Emitente.Endereco.CodigoMunicipio = "2927408"
		n.Emitente.CRT = 3
		n.Destino = 2
		n.Itens[0].CFOP = "6102"
		n.Destinatario.IndicadorIE = indicador
		n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "10.00", Aliquota: "12.0000", Valor: "1.20"}
		n.Totais.BaseICMS = "10.00"
		n.Totais.ICMS = "1.20"
		if indicador == 9 {
			n.Itens[0].DIFAL = &fiscal.DIFAL{Base: "10.00", AliquotaDestino: "20.5000", AliquotaInterestadual: "12.0000", AliquotaFCP: "2.0000", ValorDestino: "0.85", ValorFCP: "0.20"}
		}
		b, _, err := GerarXML(n)
		if err != nil {
			t.Fatal(err)
		}
		b, err = cert.Assinar(b, "infNFe")
		if err != nil {
			t.Fatal(err)
		}
		if err = xmlfiscal.ValidarXSD(context.Background(), "schemas", "", "nfe_v4.00.xsd", b); err != nil {
			t.Fatal(err)
		}
		d := etree.NewDocument()
		_ = d.ReadFromBytes(b)
		if indicador == 9 {
			for tag, want := range map[string]string{"vFCPUFDest": "0.20", "vICMSUFDest": "0.85"} {
				if d.FindElement("//total/ICMSTot/"+tag).Text() != want {
					t.Fatal(tag)
				}
			}
		}
	}
}
