package sefaz

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

func grupoIBSCBS() *fiscal.IBSCBSGrupo {
	return &fiscal.IBSCBSGrupo{Base: "10.00",
		IBSUF: fiscal.IBSCBSTributo{Aliquota: "0.10", Valor: "0.01"}, IBSMun: fiscal.IBSCBSTributo{Aliquota: "0", Valor: "0.00"}, ValorIBS: "0.01",
		CBS: fiscal.IBSCBSTributo{Aliquota: "0.90", Valor: "0.09"}}
}

// O grupo IBSCBS e o IBSCBSTot que o motor gera passam no XSD oficial (leiauteNFe_v4.00 / DFeTiposBasicos_v1.00).
func TestXSDOficialIBSCBS(t *testing.T) {
	casos := []struct {
		nome string
		ajus func(n *fiscal.Nota)
	}{
		{"integral", func(n *fiscal.Nota) {
			n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", Grupo: grupoIBSCBS()}
			n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "10.00", IBSUF: "0.01", IBSMun: "0.00", IBS: "0.01", CBS: "0.09", DifIBSUF: "0.00", DifIBSMun: "0.00", DifCBS: "0.00"}
		}},
		{"reducao_e_diferimento", func(n *fiscal.Nota) {
			g := grupoIBSCBS()
			g.CBS.PRedAliq, g.CBS.PAliqEfet, g.CBS.Valor = "60.00", AliquotaRTC("0.3600"), "0.04"
			g.IBSUF.PDif, g.IBSUF.VDif = "100.00", "0.01"
			g.IBSUF.Valor, g.ValorIBS = "0.00", "0.00"
			n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "515", Classificacao: "515001", Grupo: g}
			n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "10.00", IBSUF: "0.00", IBSMun: "0.00", IBS: "0.00", CBS: "0.04", DifIBSUF: "0.01", DifIBSMun: "0.00", DifCBS: "0.00"}
		}},
		{"imunidade_sem_grupo_de_valores", func(n *fiscal.Nota) {
			n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "410", Classificacao: "410001"}
		}},
	}
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaTeste()
			n.Emitente.CRT = 3
			n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "10.00", Aliquota: "18.00", Valor: "1.80"}
			n.Totais.BaseICMS, n.Totais.ICMS = "10.00", "1.80"
			cs.ajus(&n)
			xml, _, err := c.AssinarNota(n)
			if err != nil {
				t.Fatal(err)
			}
			if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
				t.Fatalf("nfe_v4.00.xsd reprovou a NF-e com IBS/CBS: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
			}
			antes := chamadas.Load()
			_, err = c.Autorizar(context.Background(), n)
			passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), xml) })
			// IBSCBS é o último filho de imposto e IBSCBSTot vem logo depois do ICMSTot.
			d := etree.NewDocument()
			if err := d.ReadFromBytes(xml); err != nil {
				t.Fatal(err)
			}
			imp := d.FindElement("//det/imposto")
			filhos := imp.ChildElements()
			if filhos[len(filhos)-1].Tag != "IBSCBS" {
				t.Fatalf("IBSCBS devia ser o último de imposto: %v", filhos[len(filhos)-1].Tag)
			}
			if n.Totais.IBSCBS != nil {
				total := d.FindElement("//total")
				if total.ChildElements()[1].Tag != "IBSCBSTot" {
					t.Fatalf("IBSCBSTot devia seguir o ICMSTot: %s", total.ChildElements()[1].Tag)
				}
			}
		})
	}
}

func TestIBSCBSXMLRecusaValorForaDoPadrao(t *testing.T) {
	n := notaTeste()
	n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", Grupo: &fiscal.IBSCBSGrupo{Base: "10.0", IBSUF: fiscal.IBSCBSTributo{Aliquota: "0.10", Valor: "0.01"}}}
	if _, _, err := GerarXML(n); err == nil || !strings.Contains(err.Error(), "IBS/CBS") {
		t.Fatalf("valor com 1 casa devia ser recusado: %v", err)
	}
	n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "00", Classificacao: "000001"}
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("CST de 2 dígitos devia ser recusado")
	}
}

func TestAliquotaRTC(t *testing.T) {
	for _, c := range [][2]string{{"0.9", "0.90"}, {"8.4", "8.40"}, {"0.365", "0.365"}, {"100", "100.00"}, {"0.0200", "0.02"}, {"3.3600", "3.36"}, {"0", "0.00"}} {
		if g := AliquotaRTC(c[0]); g != c[1] {
			t.Errorf("AliquotaRTC(%q) = %q, quer %q", c[0], g, c[1])
		}
	}
}
