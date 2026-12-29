package sefaz

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/xmlfiscal"
)

func TestDFeReferenciadoXML(t *testing.T) {
	origem := notaTeste()
	k1, _, err := GerarChave(origem)
	if err != nil {
		t.Fatal(err)
	}
	origem.Numero++
	k2, _, err := GerarChave(origem)
	if err != nil {
		t.Fatal(err)
	}

	n := notaTeste()
	n.Finalidade, n.TipoOperacao = 4, 0
	n.Numero = 200
	n.Itens[0].CFOP = "1202"
	n.Pagamentos = []fiscal.Pagamento{{Meio: "90", Valor: "0.00"}}
	n.NFeReferenciadas = []string{k1}
	legado, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(legado, []byte("<NFref><refNFe>"+k1+"</refNFe></NFref>")) || bytes.Contains(legado, []byte("DFeReferenciado")) {
		t.Fatalf("XML de uma origem: %s", legado)
	}
	legadoAssinado, err := certificadoTeste(t).Assinar(legado, "infNFe")
	if err != nil {
		t.Fatal(err)
	}
	if err := xmlfiscal.ValidarXSD(context.Background(), "schemas", "", "nfe_v4.00.xsd", legadoAssinado); err != nil {
		t.Fatalf("NF-e de devolução com NFref reprovada no esquema oficial: %v", err)
	}

	n.NFeReferenciadas = nil
	n.Itens = append(n.Itens, n.Itens[0])
	n.Totais.Produtos, n.Totais.Nota = "20.00", "20.00"
	n.Itens[0].DFeReferenciado = &fiscal.DFeReferenciado{ChaveAcesso: k1, NItem: 7}
	n.Itens[1].DFeReferenciado = &fiscal.DFeReferenciado{ChaveAcesso: k2}
	xml, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	for _, esperado := range []string{
		"<DFeReferenciado><chaveAcesso>" + k1 + "</chaveAcesso><nItem>7</nItem></DFeReferenciado></det>",
		"<DFeReferenciado><chaveAcesso>" + k2 + "</chaveAcesso></DFeReferenciado></det>",
	} {
		if !bytes.Contains(xml, []byte(esperado)) || bytes.Contains(xml, []byte("<NFref>")) {
			t.Fatalf("XML de várias origens: %s", xml)
		}
	}
	assinado, err := certificadoTeste(t).Assinar(xml, "infNFe")
	if err != nil {
		t.Fatal(err)
	}
	if err := xmlfiscal.ValidarXSD(context.Background(), "schemas", "", "nfe_v4.00.xsd", assinado); err != nil {
		t.Fatal(err)
	}

	n.NFeReferenciadas = []string{k1}
	if _, _, err = GerarXML(n); err == nil || !strings.Contains(err.Error(), "rejeição 1010") {
		t.Fatalf("esperava bloquear mistura de cabeçalho e itens: %v", err)
	}
	n.NFeReferenciadas = nil
	n.Itens[1].DFeReferenciado = nil
	if _, _, err = GerarXML(n); err == nil || !strings.Contains(err.Error(), "rejeição 321") {
		t.Fatalf("esperava bloquear item sem origem: %v", err)
	}
}

func TestDFeReferenciadoValidaEmitente(t *testing.T) {
	origem := notaTeste()
	k1, _, err := GerarChave(origem)
	if err != nil {
		t.Fatal(err)
	}
	origem.Emitente.CNPJ = "11222333000181"
	k2, _, err := GerarChave(origem)
	if err != nil {
		t.Fatal(err)
	}

	n := notaTeste()
	n.Finalidade = 4
	n.Itens = append(n.Itens, n.Itens[0])
	n.Itens[0].DFeReferenciado = &fiscal.DFeReferenciado{ChaveAcesso: k1, NItem: 1}
	n.Itens[1].DFeReferenciado = &fiscal.DFeReferenciado{ChaveAcesso: k2, NItem: 1}
	n.Totais.Produtos, n.Totais.Nota = "20.00", "20.00"
	n.Pagamentos = []fiscal.Pagamento{{Meio: "90", Valor: "0.00"}}
	if err := fiscal.ValidarNota(n); err == nil || !strings.Contains(err.Error(), "rejeição 1193") {
		t.Fatalf("esperava bloquear emitentes diferentes: %v", err)
	}

	// Simula uma NF avulsa: o XML informa o emitente real, cuja raiz é igual à da outra origem.
	n.OrigensDFe = map[string]fiscal.OrigemDFe{k2: {DocumentoEmitente: "12345678000276", TipoOperacao: 1}}
	if err := fiscal.ValidarNota(n); err == nil || !strings.Contains(err.Error(), "rejeição 1194") || strings.Contains(err.Error(), "rejeição 1193") {
		t.Fatalf("esperava bloquear apenas o destinatário diferente: %v", err)
	}
	n.Destinatario.Documento = "12345678000195"
	if err := fiscal.ValidarNota(n); err != nil {
		t.Fatal(err)
	}

	n.Itens[1].DFeReferenciado = nil
	n.Itens[1].CFOP = "5921"
	if err := fiscal.ValidarNota(n); err != nil {
		t.Fatalf("a VC02-14 exclui o CFOP 5921: %v", err)
	}
}
