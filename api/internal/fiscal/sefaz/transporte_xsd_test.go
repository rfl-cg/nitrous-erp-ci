package sefaz

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

func filhos(e *etree.Element) string {
	var out []string
	for _, f := range e.ChildElements() {
		out = append(out, f.Tag)
	}
	return strings.Join(out, ",")
}

func notaComTransporteCompleto() fiscal.Nota {
	n := notaTeste()
	n.Transporte = fiscal.Transporte{ModalidadeFrete: 0,
		Transportador: &fiscal.Transportador{Documento: "11222333000181", Nome: "TRANSPORTES TESTE", UF: "SP"},
		Retencao:      &fiscal.RetencaoICMSTransporte{Servico: "200.00", Base: "200.00", Aliquota: "12.00", ICMS: "24.00", CFOP: "5353", CodigoMunicipio: "3550308"},
		Veiculo:       &fiscal.VeiculoNFe{Placa: "ABC1D23", UF: "SP", RNTC: "12345678"},
		Reboques:      []fiscal.VeiculoNFe{{Placa: "DEF4567", UF: "SP"}, {Placa: "GHI8J90", UF: "MG", RNTC: "87654321"}},
		Volume:        &fiscal.VolumeNFe{Quantidade: "3", Especie: "Caixa", Marca: "Serra", Numeracao: "1 a 3", PesoLiquido: "12.500", PesoBruto: "13.000"},
	}
	n.Totais.Retencoes = &fiscal.RetencoesFederaisNFe{PIS: "0.65", COFINS: "3.00", CSLL: "1.00", BaseIRRF: "100.00", IRRF: "1.50", BasePrevidencia: "0.00"}
	return n
}

// nota-55: veículo, reboques, retTransp e retTrib passam no esquema oficial, na ordem do XSD.
func TestXSDOficialTransporteERetencoes(t *testing.T) {
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	n := notaComTransporteCompleto()
	xml, _, err := c.AssinarNota(n)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
		t.Fatalf("nfe_v4.00.xsd reprovou a nota: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
	}
	antes := chamadas.Load()
	_, err = c.Autorizar(context.Background(), n)
	passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), xml) })

	d := etree.NewDocument()
	if err := d.ReadFromBytes(xml); err != nil {
		t.Fatal(err)
	}
	if got := filhos(d.FindElement("//total")); got != "ICMSTot,retTrib" {
		t.Fatalf("total = %s", got)
	}
	// Valor zero não vai (TDec_1302Opc).
	if got := filhos(d.FindElement("//retTrib")); got != "vRetPIS,vRetCOFINS,vRetCSLL,vBCIRRF,vIRRF" {
		t.Fatalf("retTrib = %s", got)
	}
	if got := filhos(d.FindElement("//transp")); got != "modFrete,transporta,retTransp,veicTransp,reboque,reboque,vol" {
		t.Fatalf("transp = %s", got)
	}
	if got := filhos(d.FindElement("//vol")); got != "qVol,esp,marca,nVol,pesoL,pesoB" {
		t.Fatalf("vol = %s", got)
	}
	if got := filhos(d.FindElement("//retTransp")); got != "vServ,vBCRet,pICMSRet,vICMSRet,CFOP,cMunFG" {
		t.Fatalf("retTransp = %s", got)
	}
}

// Sem os campos novos, transp e total ficam exatamente como antes (os goldens cobrem o arquivo inteiro).
func TestTransporteSemCamposNovos(t *testing.T) {
	n := notaTeste()
	n.Transporte = fiscal.Transporte{ModalidadeFrete: 0, Transportador: &fiscal.Transportador{Documento: "11222333000181", Nome: "TRANSPORTES TESTE"}}
	n.Totais.Retencoes = &fiscal.RetencoesFederaisNFe{PIS: "0.00"}
	xml, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(xml); err != nil {
		t.Fatal(err)
	}
	if got := filhos(d.FindElement("//transp")); got != "modFrete,transporta" {
		t.Fatalf("transp = %s", got)
	}
	if got := filhos(d.FindElement("//total")); got != "ICMSTot" {
		t.Fatalf("total = %s", got)
	}
}

func TestTransporteRegrasOficiais(t *testing.T) {
	for _, cs := range []struct {
		nome, erro string
		mudar      func(*fiscal.Nota)
	}{
		{"interestadual_com_veiculo", "868", func(n *fiscal.Nota) { n.Destino = 2 }},
		{"placa", "placa do veículo", func(n *fiscal.Nota) { n.Transporte.Veiculo.Placa = "AB1" }},
		{"uf_reboque", "estado da placa do reboque", func(n *fiscal.Nota) { n.Transporte.Reboques[1].UF = "" }},
		{"cfop_nao_transporte", "prestação de serviço de transporte", func(n *fiscal.Nota) { n.Transporte.Retencao.CFOP = "5102" }},
		{"municipio", "município do fato gerador", func(n *fiscal.Nota) { n.Transporte.Retencao.CodigoMunicipio = "1234567" }},
		{"icms", "não confere", func(n *fiscal.Nota) { n.Transporte.Retencao.ICMS = "25.00" }},
		{"negativo", "negativo", func(n *fiscal.Nota) { n.Totais.Retencoes.PIS = "-1.00" }},
		{"seis_reboques", "no máximo 5", func(n *fiscal.Nota) {
			n.Transporte.Reboques = append(n.Transporte.Reboques, make([]fiscal.VeiculoNFe, 4)...)
		}},
	} {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaComTransporteCompleto()
			cs.mudar(&n)
			if _, _, err := GerarXML(n); err == nil || !strings.Contains(err.Error(), cs.erro) {
				t.Fatalf("esperado erro com %q, veio %v", cs.erro, err)
			}
		})
	}
	// Interestadual sem veículo: a retenção do ICMS e os tributos federais continuam valendo.
	n := notaComTransporteCompleto()
	n.Destino, n.Transporte.Veiculo, n.Transporte.Reboques = 2, nil, nil
	var erros []string
	fiscal.ConferirTransporte(55, n.Destino, n.Transporte, func(_, msg string) { erros = append(erros, msg) })
	if len(erros) != 0 {
		t.Fatalf("erros = %v", erros)
	}
	// NFC-e não leva nenhum dos grupos (rejeições 755 a 757).
	fiscal.ConferirTransporte(65, 1, fiscal.Transporte{Veiculo: &fiscal.VeiculoNFe{Placa: "ABC1D23", UF: "SP"}}, func(_, msg string) { erros = append(erros, msg) })
	if len(erros) != 1 || !strings.Contains(erros[0], "NFC-e") {
		t.Fatalf("NFC-e = %v", erros)
	}
}
