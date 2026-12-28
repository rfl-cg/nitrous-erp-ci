package notas

import (
	"strings"
	"testing"
)

const xmlDanfeRTC = `<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe">
<NFe><infNFe><emit><CRT>3</CRT></emit>
<det nItem="2"><imposto><IBSCBS><CST>410</CST><cClassTrib>410001</cClassTrib></IBSCBS></imposto></det>
<det nItem="1"><imposto>
<IS><CSTIS>000</CSTIS><vBCIS>200.00</vBCIS><pIS>5.00</pIS><vIS>10.00</vIS></IS>
<IBSCBS><CST>200</CST><cClassTrib>200001</cClassTrib><gIBSCBS>
<vBC>100.00</vBC><gIBSUF><pIBSUF>0.10</pIBSUF><gRed><pAliqEfet>0.0400</pAliqEfet></gRed><vIBSUF>0.04</vIBSUF></gIBSUF>
<gIBSMun><pIBSMun>0.00</pIBSMun><vIBSMun>0.00</vIBSMun></gIBSMun>
<gCBS><pCBS>0.90</pCBS><vCBS>0.90</vCBS></gCBS></gIBSCBS></IBSCBS>
</imposto></det><total>
<ICMSTot><vFCP>1.01</vFCP><vICMSUFDest>2.02</vICMSUFDest></ICMSTot>
<ISSQNtot><vServ>80.00</vServ><vBC>80.00</vBC><vISS>2.40</vISS></ISSQNtot>
<ISTot><vIS>10.00</vIS></ISTot>
<IBSCBSTot><vBCIBSCBS>100.00</vBCIBSCBS><gIBS><gIBSUF><vIBSUF>0.04</vIBSUF></gIBSUF><gIBSMun><vIBSMun>0.00</vIBSMun></gIBSMun></gIBS>
<gCBS><vCBS>0.90</vCBS></gCBS><gMono><vIBSMono>2.00</vIBSMono><vCBSMono>3.00</vCBSMono><vIBSMonoReten>4.00</vIBSMonoReten><vCBSMonoReten>5.00</vCBSMonoReten></gMono></IBSCBSTot>
</total></infNFe></NFe></nfeProc>`

func TestDanfePDFRTC(t *testing.T) {
	d := exemploDanfePDF()
	d.Itens[0].Ordem = 1
	d.Itens = append(d.Itens, DanfeItem{Ordem: 2, Descricao: "Item imune"})
	aplicarRTC(&d, xmlDanfeRTC)
	if d.RTC == nil || d.RTC.CBSMonoReten != "5.00" || d.RTC.CRT != "3" || d.RTC.IBSMun != "0.00" {
		t.Fatalf("totais RTC: %+v", d.RTC)
	}
	item := d.Itens[0].RTC
	if item == nil || item.AliqIBSUF != "0.0400" || item.AliqCBS != "0.90" || item.BaseIS != "200.00" || item.IS != "10.00" {
		t.Fatalf("item RTC: %+v", item)
	}
	if item := d.Itens[1].RTC; item == nil || item.Classificacao != "410001" || item.Base != "" {
		t.Fatalf("item sem valores: %+v", item)
	}
	pdf, err := renderizarDanfePDF(d)
	if err != nil {
		t.Fatal(err)
	}
	s := conteudoPDF(t, pdf)
	cod := novoPDF("Helvetica").cod
	pos := -1
	for _, trecho := range []string{"Total do ICMS/IPI", "Valor do DIFAL na UF de destino", "Total do IBS/CBS/IS", "Valor do Imposto Seletivo", "10,00", "Cálculo do ISSQN", "Dados dos produtos / serviços", "cClassTrib 200001", "IBS UF 0,0400%", "IS 10,00"} {
		prox := strings.Index(s[pos+1:], cod(trecho))
		if prox < 0 {
			t.Fatalf("trecho ausente ou fora de ordem: %q", trecho)
		}
		pos += prox + 1
	}
	d.Modelo = NFCe
	pdf, err = renderizarDanfePDF(d)
	if err != nil {
		t.Fatal(err)
	}
	s = conteudoPDF(t, pdf)
	for _, trecho := range []string{"Valor da CBS", "Valor do IBS UF", "Imposto Seletivo", "10,00"} {
		if !strings.Contains(s, cod(trecho)) {
			t.Errorf("cupom sem %q", trecho)
		}
	}
}

func TestDanfeSemRTC(t *testing.T) {
	for _, conteudo := range []string{
		"",
		`<NFe><infNFe><emit><CRT>3</CRT></emit><total><ISTot><vIS>10.00</vIS></ISTot></total></infNFe></NFe>`,
		`<nfeProc><protNFe><IBSCBSTot/></protNFe></nfeProc>`,
	} {
		d := exemploDanfePDF()
		aplicarRTC(&d, conteudo)
		if d.RTC != nil || d.Itens[0].RTC != nil {
			t.Fatalf("RTC indevido: %+v", d.RTC)
		}
	}
}

// Nota do Simples (gTribSN, NT 2026.005): o DANFE mostra o vIBSSN e o vCBSSN nas posições do IBS e da CBS, no total e no item.
func TestDanfePDFTribSN(t *testing.T) {
	const xmlSN = `<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe"><NFe><infNFe><emit><CRT>1</CRT></emit>
<det nItem="1"><imposto><IBSCBS><CST>000</CST><cClassTrib>000001</cClassTrib><gTribSN><gIBSSN><pIBSSN>0.50</pIBSSN><vIBSSN>0.45</vIBSSN></gIBSSN>
<gCBSSN><pCBSSN>1.2345</pCBSSN><vCBSSN>1.11</vCBSSN></gCBSSN></gTribSN></IBSCBS></imposto></det>
<total><IBSCBSTot><vBCIBSCBS>0.00</vBCIBSCBS><gTribSN><vIBSSN>0.45</vIBSSN><vCBSSN>1.11</vCBSSN></gTribSN></IBSCBSTot></total></infNFe></NFe></nfeProc>`
	d := exemploDanfePDF()
	d.Itens[0].Ordem = 1
	aplicarRTC(&d, xmlSN)
	if d.RTC == nil || d.RTC.IBSSN != "0.45" || d.RTC.CBSSN != "1.11" || d.RTC.CRT != "1" {
		t.Fatalf("totais do Simples: %+v", d.RTC)
	}
	if it := d.Itens[0].RTC; it == nil || it.AliqCBSSN != "1.2345" || it.IBSSN != "0.45" || it.CBSSN != "1.11" {
		t.Fatalf("item do Simples: %+v", it)
	}
	pdf, err := renderizarDanfePDF(d)
	if err != nil {
		t.Fatal(err)
	}
	s := conteudoPDF(t, pdf)
	cod := novoPDF("Helvetica").cod
	for _, trecho := range []string{"Valor da CBS do Simples", "Valor do IBS do Simples", "1,11", "CBS SN 1,2345%", "IBS SN 0,45"} {
		if !strings.Contains(s, cod(trecho)) {
			t.Fatalf("trecho ausente no DANFE do Simples: %q", trecho)
		}
	}
	d.Modelo = NFCe
	if pdf, err = renderizarDanfePDF(d); err != nil {
		t.Fatal(err)
	}
	s = conteudoPDF(t, pdf)
	if !strings.Contains(s, cod("Valor da CBS do Simples")) || strings.Contains(s, cod("Valor total do IBS")) {
		t.Fatal("cupom do Simples: CBS do Simples sem repetir o IBS total")
	}
}
