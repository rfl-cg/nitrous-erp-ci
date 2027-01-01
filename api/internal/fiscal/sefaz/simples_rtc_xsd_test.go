package sefaz

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

// X-30: tpRegimeIBSCBS (C21a) e cAtivSN (I17d) da NT 2026.005 passam no esquema oficial PL 010h v1.03 (leiauteNFe_v4.00.xsd),
// na NF-e e na NFC-e, no Simples e no regime normal, e ficam na posição do leiaute: tpRegimeIBSCBS logo depois de CRT, cAtivSN logo depois de indTot.
func TestXSDOficialSimplesRTC(t *testing.T) {
	normal := func(n *fiscal.Nota) {
		n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "10.00", Aliquota: "18.00", Valor: "1.80"}
		n.Totais.BaseICMS, n.Totais.ICMS = "10.00", "1.80"
	}
	casos := []struct {
		nome          string
		crt, regime   int
		atividade     string
		ajus          func(n *fiscal.Nota)
		temRegime     bool
		temAtividade  bool
		regimeEsperad string
	}{
		{"simples_sem_regime_regular", 1, 0, "01", nil, false, true, ""},
		{"simples_com_regime_regular", 1, 1, "01", nil, true, true, "1"},
		{"simples_excesso_sublimite_com_regime_regular", 2, 1, "02", normal, true, true, "1"},
		{"normal_opcao_pendente_crt1", 3, 2, "01", normal, true, true, "2"},
		{"normal_opcao_pendente_crt2", 3, 3, "03", normal, true, true, "3"},
		{"normal_opcao_pendente_com_regime_regular", 3, 4, "90", normal, true, true, "4"},
		{"simples_zfm", 1, 1, "04", nil, true, true, "1"},
		{"normal_comum_sem_os_campos", 3, 0, "", normal, false, false, ""},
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
				n.Emissao = time.Date(2027, 1, 1, 0, 0, 0, 0, time.FixedZone("BRT", -3*3600))
				n.Modelo = modelo
				if modelo == 65 {
					n.Destinatario = nil
				}
				n.Emitente.CRT, n.Emitente.RegimeIBSCBS = cs.crt, cs.regime
				if cs.ajus != nil {
					cs.ajus(&n)
				}
				n.Itens[0].AtividadeSN = cs.atividade
				xml, _, err := c.AssinarNota(n)
				if err != nil {
					t.Fatal(err)
				}
				if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
					t.Fatalf("nfe_v4.00.xsd (PL 010h) reprovou a nota: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
				}
				antes := chamadas.Load()
				_, err = c.Autorizar(context.Background(), n)
				passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), xml) })

				d := etree.NewDocument()
				if err := d.ReadFromBytes(xml); err != nil {
					t.Fatal(err)
				}
				emit := d.FindElement("//infNFe/emit")
				if r := emit.SelectElement("tpRegimeIBSCBS"); (r != nil) != cs.temRegime || (r != nil && r.Text() != cs.regimeEsperad) {
					t.Fatalf("tpRegimeIBSCBS: presente=%v, esperado presente=%v (%s)", r != nil, cs.temRegime, cs.regimeEsperad)
				} else if r != nil {
					filhos := emit.ChildElements()
					if filhos[len(filhos)-2].Tag != "CRT" || filhos[len(filhos)-1] != r {
						t.Fatalf("tpRegimeIBSCBS devia vir logo depois do CRT, no fim do emit")
					}
				}
				prod := d.FindElement("//det/prod")
				if a := prod.SelectElement("cAtivSN"); (a != nil) != cs.temAtividade || (a != nil && a.Text() != cs.atividade) {
					t.Fatalf("cAtivSN: presente=%v, esperado presente=%v (%s)", a != nil, cs.temAtividade, cs.atividade)
				} else if a != nil {
					filhos := prod.ChildElements()
					for i, f := range filhos {
						if f == a && filhos[i-1].Tag != "indTot" {
							t.Fatalf("cAtivSN devia vir logo depois de indTot, veio depois de %s", filhos[i-1].Tag)
						}
					}
				}
			})
		}
	}
}

// O esquema barra valor fora da lista de tpRegimeIBSCBS e de cAtivSN (confere que o XSD embutido é mesmo o 010h, não só que aceita as tags).
func TestXSDOficialSimplesRTCReprovaInvalido(t *testing.T) {
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	n := notaTeste()
	n.Emissao = time.Date(2027, 1, 1, 0, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	n.Emitente.RegimeIBSCBS = 1
	n.Itens[0].AtividadeSN = "01"
	xml, _, err := c.AssinarNota(n)
	if err != nil {
		t.Fatal(err)
	}
	for nome, ruim := range map[string]string{
		"tpRegimeIBSCBS 5":      strings.Replace(string(xml), "<tpRegimeIBSCBS>1<", "<tpRegimeIBSCBS>5<", 1),
		"tpRegimeIBSCBS 0":      strings.Replace(string(xml), "<tpRegimeIBSCBS>1<", "<tpRegimeIBSCBS>0<", 1),
		"cAtivSN 05":            strings.Replace(string(xml), "<cAtivSN>01<", "<cAtivSN>05<", 1),
		"cAtivSN 1":             strings.Replace(string(xml), "<cAtivSN>01<", "<cAtivSN>1<", 1),
		"cAtivSN fora de lugar": strings.Replace(strings.Replace(string(xml), "<cAtivSN>01</cAtivSN>", "", 1), "<vProd>10.00</vProd>", "<cAtivSN>01</cAtivSN><vProd>10.00</vProd>", 1),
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

// O motor nunca monta nota com os campos incoerentes com o CRT (NT 2026.005 §2.1 e §2.2): ValidarNota barra antes de assinar.
func TestSimplesRTCCoerenciaComOCRT(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	casos := []struct {
		nome, esperado string
		ajus           func(n *fiscal.Nota)
	}{
		{"regime 1 no CRT 3", "tpRegimeIBSCBS 1", func(n *fiscal.Nota) { n.Emitente.CRT, n.Emitente.RegimeIBSCBS = 3, 1 }},
		{"regime 2 no CRT 1", "tpRegimeIBSCBS 2", func(n *fiscal.Nota) { n.Emitente.RegimeIBSCBS = 2 }},
		{"regime 7", "tpRegimeIBSCBS 7", func(n *fiscal.Nota) { n.Emitente.RegimeIBSCBS = 7 }},
		{"MEI com regime", "tpRegimeIBSCBS 1", func(n *fiscal.Nota) { n.Emitente.CRT, n.Emitente.RegimeIBSCBS = 4, 1 }},
		{"cAtivSN no regime normal comum", "cAtivSN só se informa", func(n *fiscal.Nota) {
			n.Emitente.CRT = 3
			n.Itens[0].ICMS = fiscal.ICMS{CST: "60"}
			n.Itens[0].AtividadeSN = "01"
		}},
		{"cAtivSN no MEI", "cAtivSN só se informa", func(n *fiscal.Nota) { n.Emitente.CRT = 4; n.Itens[0].AtividadeSN = "01" }},
		{"cAtivSN inválido", `cAtivSN "05" inválido`, func(n *fiscal.Nota) { n.Itens[0].AtividadeSN = "05" }},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaTeste()
			n.Emissao = time.Date(2027, 1, 1, 0, 0, 0, 0, time.FixedZone("BRT", -3*3600))
			cs.ajus(&n)
			_, _, err := c.AssinarNota(n)
			if err == nil || !strings.Contains(err.Error(), cs.esperado) {
				t.Fatalf("esperava recusa citando %q, veio: %v", cs.esperado, err)
			}
		})
	}
}

func TestSimplesRTCRegimeRegularNoLimiteDaVigencia(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	n := notaTeste()
	n.Emitente.RegimeIBSCBS = fiscal.RegimeIBSCBSSimplesRegular
	n.Itens[0].AtividadeSN = "01"
	inicio := time.Date(2027, 1, 1, 0, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	for _, caso := range []struct {
		emissao   time.Time
		temRegime bool
	}{
		{inicio.Add(-time.Second), false},
		{inicio, true},
	} {
		n.Emissao = caso.emissao
		xml, _, err := c.AssinarNota(n)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(xml), "<tpRegimeIBSCBS>1</tpRegimeIBSCBS>") != caso.temRegime ||
			!strings.Contains(string(xml), "<cAtivSN>01</cAtivSN>") {
			t.Fatalf("campos do Simples incorretos em %s: %s", caso.emissao, xml)
		}
	}
}
