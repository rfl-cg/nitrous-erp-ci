package sefaz

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
)

// V27-01 e V27-02: a nota datada de 2027 em diante, sem PIS nem Cofins e com o IBS e a CBS de 2027, passa no esquema oficial e nas
// conferências do motor, na NF-e e na NFC-e, no regime normal e no Simples. Datas fixas (no fuso de Brasília).
func TestXSDOficialVirada2027SemPISCOFINS(t *testing.T) {
	brt := time.FixedZone("BRT", -3*3600)
	datas := map[string]time.Time{
		"virada": time.Date(2027, 1, 1, 0, 0, 0, 0, brt),
		"junho":  time.Date(2027, 6, 15, 10, 0, 0, 0, brt),
		"2028":   time.Date(2028, 3, 10, 10, 0, 0, 0, brt),
	}
	casos := map[string]func(n *fiscal.Nota){
		"normal": func(n *fiscal.Nota) {
			n.Emitente.CRT = 3
			n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "10.00", Aliquota: "18.00", Valor: "1.80"}
			n.Totais.BaseICMS, n.Totais.ICMS = "10.00", "1.80"
			n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", Grupo: &fiscal.IBSCBSGrupo{Base: "10.00",
				IBSUF: fiscal.IBSCBSTributo{Aliquota: "0.05", Valor: "0.01"}, IBSMun: fiscal.IBSCBSTributo{Aliquota: "0.05", Valor: "0.01"}, ValorIBS: "0.02",
				CBS: fiscal.IBSCBSTributo{Aliquota: "10.40", Valor: "1.04"}}}
			n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "10.00", IBSUF: "0.01", IBSMun: "0.01", IBS: "0.02", CBS: "1.04", DifIBSUF: "0.00", DifIBSMun: "0.00", DifCBS: "0.00"}
		},
		"simples": func(n *fiscal.Nota) {
			n.Emitente.CRT = 1
			n.Itens[0].AtividadeSN = "01"
			n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", TribSN: &fiscal.TribSN{PIBSSN: "0.50", VIBSSN: "0.05", PCBSSN: "1.20", VCBSSN: "0.12"}}
			n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "0.00", SemGIBSCBS: true, TribSN: &fiscal.TribSNTotais{VIBSSN: "0.05", VCBSSN: "0.12"}}
		},
		// Excesso de sublimite (CRT 2): gIBSCBS com a CBS zerada e, no gTribSN, só a CBS do Simples.
		"sublimite": func(n *fiscal.Nota) {
			n.Emitente.CRT = 2 // o CRT 2 usa CST no ICMS, como o regime normal
			n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "10.00", Aliquota: "18.00", Valor: "1.80"}
			n.Totais.BaseICMS, n.Totais.ICMS = "10.00", "1.80"
			n.Itens[0].AtividadeSN = "01"
			n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", Grupo: &fiscal.IBSCBSGrupo{Base: "10.00",
				IBSUF: fiscal.IBSCBSTributo{Aliquota: "0.05", Valor: "0.01"}, IBSMun: fiscal.IBSCBSTributo{Aliquota: "0.05", Valor: "0.01"}, ValorIBS: "0.02",
				CBS: fiscal.IBSCBSTributo{Aliquota: "0.00", Valor: "0.00"}}, TribSN: &fiscal.TribSN{PCBSSN: "1.20", VCBSSN: "0.12"}}
			n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "10.00", IBSUF: "0.01", IBSMun: "0.01", IBS: "0.02", CBS: "0.00", DifIBSUF: "0.00", DifIBSMun: "0.00", DifCBS: "0.00",
				TribSN: &fiscal.TribSNTotais{VIBSSN: "0.00", VCBSSN: "0.12"}}
		},
		// Loja que não está em «emitir»: só some o PIS e a Cofins.
		"sem_ibscbs": func(n *fiscal.Nota) { n.Emitente.CRT = 1 },
	}
	for _, modelo := range []int{55, 65} {
		cfg := ConfigNFCe{}
		if modelo == 65 {
			cfg = ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr", URLConsulta: "https://consulta.nitrous.test/chave"}
		}
		c, chamadas := clienteOficial(t, modelo, cfg)
		for nomeData, data := range datas {
			for nome, ajustar := range casos {
				t.Run(map[int]string{55: "nfe_", 65: "nfce_"}[modelo]+nome+"_"+nomeData, func(t *testing.T) {
					n := notaTeste()
					n.Emissao, n.Modelo = data, modelo
					if modelo == 65 {
						n.Destinatario = nil
					}
					n.Itens[0].PIS, n.Itens[0].COFINS = fiscal.Contribuicao{}, fiscal.Contribuicao{}
					n.Totais.PIS, n.Totais.COFINS = "0.00", "0.00"
					ajustar(&n)
					xml, _, err := c.AssinarNota(n)
					if err != nil {
						t.Fatal(err)
					}
					if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
						t.Fatalf("nfe_v4.00.xsd reprovou: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
					}
					antes := chamadas.Load()
					_, err = c.Autorizar(context.Background(), n)
					passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), xml) })
					s := string(xml)
					if strings.Contains(s, "<PIS>") || strings.Contains(s, "<COFINS>") || !strings.Contains(s, "<vPIS>0.00</vPIS><vCOFINS>0.00</vCOFINS>") {
						t.Fatalf("PIS/Cofins depois de 2027: %s", s)
					}
				})
			}
		}
	}
}

// Até 31/12/2026 a nota sem CST de PIS continua recusada: o grupo só some a partir de 2027.
func TestSemCSTDePISContinuaRecusadoEm2026(t *testing.T) {
	n := notaTeste()
	n.Emissao = time.Date(2026, 12, 31, 23, 59, 59, 0, time.FixedZone("BRT", -3*3600))
	n.Itens[0].PIS, n.Itens[0].COFINS = fiscal.Contribuicao{}, fiscal.Contribuicao{}
	if _, _, err := GerarXML(n); err == nil || !strings.Contains(err.Error(), "PIS") {
		t.Fatalf("era para recusar: %v", err)
	}
}
