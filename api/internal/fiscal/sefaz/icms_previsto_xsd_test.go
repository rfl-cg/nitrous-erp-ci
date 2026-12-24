package sefaz

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

// X-42: o grupo NB01 (ICMSPrevistoPagtoAntecip), tpNFDebito, gCompraGov e gPagAntecipado passam no esquema oficial PL 010h v1.03.
func TestXSDOficialICMSPrevisto(t *testing.T) {
	base := "3526111234567800019555001000000123112345678"
	dv, err := DigitoVerificador(base)
	if err != nil {
		t.Fatal(err)
	}
	chave := base + strconv.Itoa(dv)
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	casos := []struct {
		nome string
		ajus func(n *fiscal.Nota)
	}{
		{"debito_06_valor", func(n *fiscal.Nota) {
			n.Finalidade, n.TipoNotaDebito = 6, "06"
			n.Itens[0].ICMS = fiscal.ICMS{Previsto: true, ValorPrevisto: "1.80"}
		}},
		{"debito_06_zero_2027_sem_pis_cofins", func(n *fiscal.Nota) {
			n.Emissao = time.Date(2027, 3, 2, 12, 0, 0, 0, n.Emissao.Location())
			n.Finalidade, n.TipoNotaDebito = 6, "06"
			n.Itens[0].ICMS = fiscal.ICMS{Previsto: true, ValorPrevisto: "0.00"}
			n.Itens[0].PIS, n.Itens[0].COFINS = fiscal.Contribuicao{}, fiscal.Contribuicao{}
		}},
		{"oper_gov_4_com_nfref", func(n *fiscal.Nota) {
			n.NFeReferenciadas = []string{chave}
			n.CompraGov = &fiscal.CompraGov{TipoEnte: 4, Redutor: "10.0000", TipoOperacao: 4}
			n.Itens[0].ICMS = fiscal.ICMS{Previsto: true, ValorPrevisto: "0.00"}
		}},
		{"oper_gov_3_com_referencia", func(n *fiscal.Nota) {
			n.CompraGov = &fiscal.CompraGov{TipoEnte: 1, Redutor: "0", TipoOperacao: 3, DFeAnteriores: []string{chave}}
			n.PagamentosAntecipados = []string{chave}
		}},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaTeste()
			cs.ajus(&n)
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
			if n.Itens[0].ICMS.Previsto {
				e := d.FindElement("//det/imposto/ICMS/ICMSPrevistoPagtoAntecip/vICMSPrevisto")
				if e == nil || e.Text() != n.Itens[0].ICMS.ValorPrevisto || d.FindElement("//det/imposto/ICMS/ICMSSN102") != nil {
					t.Fatalf("grupo NB01 ausente ou com valor errado: %s", xml)
				}
			}
			if n.TipoNotaDebito != "" {
				ide := d.FindElement("//infNFe/ide")
				f := ide.ChildElements()
				for i, el := range f {
					if el.Tag == "finNFe" && f[i+1].Tag != "tpNFDebito" {
						t.Fatalf("tpNFDebito devia vir logo depois de finNFe")
					}
				}
			}
		})
	}
}

func TestICMSPrevistoSemCSTNoXML(t *testing.T) {
	n := notaTeste()
	n.Finalidade, n.TipoNotaDebito = 6, "06"
	n.Itens[0].ICMS = fiscal.ICMS{Previsto: true, ValorPrevisto: "1.00", CSOSN: "102"}
	if _, _, err := GerarXML(n); err == nil || !strings.Contains(err.Error(), "CSOSN") {
		t.Fatalf("esperava recusa de CSOSN junto do NB01, veio %v", err)
	}
}
