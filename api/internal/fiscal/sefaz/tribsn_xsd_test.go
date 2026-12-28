package sefaz

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
)

// X-30b: o gTribSN do item (UB115a a UB115g) e do total (W59h) da NT 2026.005 passam no esquema oficial PL 010h v1.03, na NF-e e na
// NFC-e, e saem exatamente como o XML dourado abaixo (posição e formato do TTribSN e do TIBSCBSMonoTot).
func TestXSDOficialTribSN(t *testing.T) {
	janeiro := time.Date(2027, 1, 1, 0, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	normal := func(n *fiscal.Nota) {
		n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "10.00", Aliquota: "18.00", Valor: "1.80"}
		n.Totais.BaseICMS, n.Totais.ICMS = "10.00", "1.80"
	}
	casos := []struct {
		nome         string
		crt, regime  int
		ajus         func(n *fiscal.Nota)
		item, total  string
		comAtividade string
	}{
		{
			nome: "simples_sem_regime_regular", crt: 1, comAtividade: "01",
			ajus: func(n *fiscal.Nota) {
				n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", TribSN: &fiscal.TribSN{PIBSSN: "0.50", VIBSSN: "0.05", PCBSSN: AliquotaRTC("1.2345"), VCBSSN: "0.12"}}
				n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "0.00", SemGIBSCBS: true, TribSN: &fiscal.TribSNTotais{VIBSSN: "0.05", VCBSSN: "0.12"}}
			},
			item:  `<IBSCBS><CST>000</CST><cClassTrib>000001</cClassTrib><gTribSN><gIBSSN><pIBSSN>0.50</pIBSSN><vIBSSN>0.05</vIBSSN></gIBSSN><gCBSSN><pCBSSN>1.2345</pCBSSN><vCBSSN>0.12</vCBSSN></gCBSSN></gTribSN></IBSCBS>`,
			total: `<IBSCBSTot><vBCIBSCBS>0.00</vBCIBSCBS><gTribSN><vIBSSN>0.05</vIBSSN><vCBSSN>0.12</vCBSSN></gTribSN></IBSCBSTot>`,
		},
		{
			nome: "simples_operacao_nao_tributavel_zerada", crt: 1, comAtividade: "90",
			ajus: func(n *fiscal.Nota) {
				n.Itens[0].CFOP = "5152"
				n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "410", Classificacao: "410999", TribSN: &fiscal.TribSN{PIBSSN: "0.50", VIBSSN: "0.00", PCBSSN: "1.20", VCBSSN: "0.00"}}
				n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "0.00", SemGIBSCBS: true, TribSN: &fiscal.TribSNTotais{VIBSSN: "0.00", VCBSSN: "0.00"}}
			},
			item:  `<IBSCBS><CST>410</CST><cClassTrib>410999</cClassTrib><gTribSN><gIBSSN><pIBSSN>0.50</pIBSSN><vIBSSN>0.00</vIBSSN></gIBSSN><gCBSSN><pCBSSN>1.20</pCBSSN><vCBSSN>0.00</vCBSSN></gCBSSN></gTribSN></IBSCBS>`,
			total: `<IBSCBSTot><vBCIBSCBS>0.00</vBCIBSCBS><gTribSN><vIBSSN>0.00</vIBSSN><vCBSSN>0.00</vCBSSN></gTribSN></IBSCBSTot>`,
		},
		{
			nome: "normal_opcao_pendente_crt1", crt: 3, regime: 2, comAtividade: "01",
			ajus: func(n *fiscal.Nota) {
				normal(n)
				n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", Grupo: grupoIBSCBS(), TribSN: &fiscal.TribSN{PIBSSN: "0.50", VIBSSN: "0.05", PCBSSN: "1.20", VCBSSN: "0.12"}}
				n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "10.00", IBSUF: "0.01", IBSMun: "0.00", IBS: "0.01", CBS: "0.09", DifIBSUF: "0.00", DifIBSMun: "0.00", DifCBS: "0.00", TribSN: &fiscal.TribSNTotais{VIBSSN: "0.05", VCBSSN: "0.12"}}
			},
			item:  `<IBSCBS><CST>000</CST><cClassTrib>000001</cClassTrib><gIBSCBS><vBC>10.00</vBC><gIBSUF><pIBSUF>0.10</pIBSUF><vIBSUF>0.01</vIBSUF></gIBSUF><gIBSMun><pIBSMun>0</pIBSMun><vIBSMun>0.00</vIBSMun></gIBSMun><vIBS>0.01</vIBS><gCBS><pCBS>0.90</pCBS><vCBS>0.09</vCBS></gCBS></gIBSCBS><gTribSN><gIBSSN><pIBSSN>0.50</pIBSSN><vIBSSN>0.05</vIBSSN></gIBSSN><gCBSSN><pCBSSN>1.20</pCBSSN><vCBSSN>0.12</vCBSSN></gCBSSN></gTribSN></IBSCBS>`,
			total: `<IBSCBSTot><vBCIBSCBS>10.00</vBCIBSCBS><gIBS><gIBSUF><vDif>0.00</vDif><vDevTrib>0.00</vDevTrib><vIBSUF>0.01</vIBSUF></gIBSUF><gIBSMun><vDif>0.00</vDif><vDevTrib>0.00</vDevTrib><vIBSMun>0.00</vIBSMun></gIBSMun><vIBS>0.01</vIBS><vCredPres>0.00</vCredPres><vCredPresCondSus>0.00</vCredPresCondSus></gIBS><gCBS><vDif>0.00</vDif><vDevTrib>0.00</vDevTrib><vCBS>0.09</vCBS><vCredPres>0.00</vCredPres><vCredPresCondSus>0.00</vCredPresCondSus></gCBS><gTribSN><vIBSSN>0.05</vIBSSN><vCBSSN>0.12</vCBSSN></gTribSN></IBSCBSTot>`,
		},
		{
			nome: "normal_opcao_pendente_crt2_so_cbs", crt: 3, regime: 3, comAtividade: "01",
			ajus: func(n *fiscal.Nota) {
				normal(n)
				n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", Grupo: grupoIBSCBS(), TribSN: &fiscal.TribSN{PCBSSN: "1.20", VCBSSN: "0.12"}}
				n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "10.00", IBSUF: "0.01", IBSMun: "0.00", IBS: "0.01", CBS: "0.09", DifIBSUF: "0.00", DifIBSMun: "0.00", DifCBS: "0.00", TribSN: &fiscal.TribSNTotais{VIBSSN: "0.00", VCBSSN: "0.12"}}
			},
			item: `<gTribSN><gCBSSN><pCBSSN>1.20</pCBSSN><vCBSSN>0.12</vCBSSN></gCBSSN></gTribSN></IBSCBS>`,
		},
	}
	trecho := func(xml, tag string) string {
		return regexp.MustCompile(`<` + tag + `>.*?</` + tag + `>`).FindString(xml)
	}
	for _, modelo := range []int{55, 65} {
		cfg := ConfigNFCe{}
		if modelo == 65 {
			cfg = ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr", URLConsulta: "https://consulta.nitrous.test/chave"}
		}
		c, chamadas := clienteOficial(t, modelo, cfg)
		for _, cs := range casos {
			t.Run(map[int]string{55: "nfe_", 65: "nfce_"}[modelo]+cs.nome, func(t *testing.T) {
				n := notaTeste()
				n.Emissao = janeiro
				n.Modelo = modelo
				if modelo == 65 {
					n.Destinatario = nil
				}
				n.Emitente.CRT, n.Emitente.RegimeIBSCBS = cs.crt, cs.regime
				n.Itens[0].AtividadeSN = cs.comAtividade
				cs.ajus(&n)
				xml, _, err := c.AssinarNota(n)
				if err != nil {
					t.Fatal(err)
				}
				if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
					t.Fatalf("nfe_v4.00.xsd (PL 010h) reprovou o gTribSN: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
				}
				antes := chamadas.Load()
				_, err = c.Autorizar(context.Background(), n)
				passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), xml) })
				s := string(xml)
				if cs.total == "" {
					if !strings.Contains(trecho(s, "IBSCBS"), cs.item) {
						t.Fatalf("IBSCBS do item:\n%s\nnão termina com\n%s", trecho(s, "IBSCBS"), cs.item)
					}
					return
				}
				if got := trecho(s, "IBSCBS"); got != cs.item {
					t.Fatalf("IBSCBS do item difere do dourado:\n got %s\nwant %s", got, cs.item)
				}
				if got := trecho(s, "IBSCBSTot"); got != cs.total {
					t.Fatalf("IBSCBSTot difere do dourado:\n got %s\nwant %s", got, cs.total)
				}
			})
		}
	}
}

// O esquema barra gTribSN fora de ordem ou sem o gCBSSN obrigatório (confere que o XSD embutido valida o grupo novo).
func TestXSDOficialTribSNReprovaInvalido(t *testing.T) {
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	n := notaTeste()
	n.Emissao = time.Date(2027, 1, 1, 0, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	n.Itens[0].AtividadeSN = "01"
	n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", TribSN: &fiscal.TribSN{PIBSSN: "0.50", VIBSSN: "0.05", PCBSSN: "1.20", VCBSSN: "0.12"}}
	n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "0.00", SemGIBSCBS: true, TribSN: &fiscal.TribSNTotais{VIBSSN: "0.05", VCBSSN: "0.12"}}
	xml, _, err := c.AssinarNota(n)
	if err != nil {
		t.Fatal(err)
	}
	for nome, ruim := range map[string]string{
		"sem gCBSSN":       regexp.MustCompile(`<gCBSSN>.*?</gCBSSN>`).ReplaceAllString(string(xml), ""),
		"gCBSSN antes":     strings.Replace(string(xml), "<gIBSSN><pIBSSN>0.50</pIBSSN><vIBSSN>0.05</vIBSSN></gIBSSN><gCBSSN><pCBSSN>1.20</pCBSSN><vCBSSN>0.12</vCBSSN></gCBSSN>", "<gCBSSN><pCBSSN>1.20</pCBSSN><vCBSSN>0.12</vCBSSN></gCBSSN><gIBSSN><pIBSSN>0.50</pIBSSN><vIBSSN>0.05</vIBSSN></gIBSSN>", 1),
		"pIBSSN 5 casas":   strings.Replace(string(xml), "<pIBSSN>0.50<", "<pIBSSN>0.50001<", 1),
		"total sem vCBSSN": strings.Replace(string(xml), "<vIBSSN>0.05</vIBSSN><vCBSSN>0.12</vCBSSN></gTribSN></IBSCBSTot>", "<vIBSSN>0.05</vIBSSN></gTribSN></IBSCBSTot>", 1),
	} {
		if ruim == string(xml) {
			t.Fatalf("%s: o teste não alterou o XML", nome)
		}
		if err := c.validarXSD(context.Background(), "nfe_v4.00.xsd", []byte(ruim)); err == nil {
			t.Fatalf("%s deveria ser reprovado pelo esquema", nome)
		}
	}
	if chamadas.Load() != 0 {
		t.Fatal("nada deveria ser transmitido")
	}
}
