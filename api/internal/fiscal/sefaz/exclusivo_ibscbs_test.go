package sefaz

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

// notaExclusiva é uma NF-e do contribuinte exclusivo de IBS/CBS (X-41, NT 2026.007): sem IE, sem ICMS e com IBSCBS.
func notaExclusiva() fiscal.Nota {
	n := notaTeste()
	n.Emitente.CRT = 3
	n.Emitente.IE = ""
	n.Emitente.ExclusivoIBSCBS = true
	n.Itens[0].ICMS = fiscal.ICMS{}
	n.Itens[0].IBSCBS = &fiscal.IBSCBS{CST: "000", Classificacao: "000001", Grupo: grupoIBSCBS()}
	n.Totais.IBSCBS = &fiscal.IBSCBSTotais{Base: "10.00", IBSUF: "0.01", IBSMun: "0.00", IBS: "0.01", CBS: "0.09", DifIBSUF: "0.00", DifIBSMun: "0.00", DifCBS: "0.00"}
	n.Totais.BaseICMS, n.Totais.ICMS = "0.00", "0.00"
	return n
}

// A NF-e sem IE e sem ICMS passa no XSD oficial (PL 010h embutido) e não leva emit/IE nem det/imposto/ICMS.
func TestXSDOficialNFeExclusivoIBSCBSSemIE(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	n := notaExclusiva()
	xml, _, err := c.AssinarNota(n)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
		t.Fatalf("nfe_v4.00.xsd reprovou a NF-e sem IE: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(xml); err != nil {
		t.Fatal(err)
	}
	if d.FindElement("//emit/IE") != nil || d.FindElement("//det/imposto/ICMS") != nil || d.FindElement("//det/imposto/ICMSUFDest") != nil {
		t.Fatal("a NF-e exclusiva não pode levar IE, ICMS nem ICMSUFDest")
	}
	if d.FindElement("//det/imposto/IBSCBS") == nil {
		t.Fatal("falta o IBSCBS")
	}
}

func TestGerarXMLExclusivoIBSCBSRecusaNFCeEIEInformada(t *testing.T) {
	n := notaExclusiva()
	n.Emitente.IE = "123456789"
	if _, _, err := GerarXML(n); err == nil || !strings.Contains(err.Error(), "exclusivo") {
		t.Fatalf("IE informada no perfil exclusivo devia ser recusada: %v", err)
	}
	n = notaExclusiva()
	n.Modelo = 65
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("NFC-e sem IE devia ser recusada (156)")
	}
}

// A loja normal sai idêntica: o XML de uma nota normal confere byte a byte com o gerado antes do X-41.
func TestGerarXMLNotaNormalIdenticaAoOuro(t *testing.T) {
	xml, _, err := GerarXML(notaTeste())
	if err != nil {
		t.Fatal(err)
	}
	ouro, err := os.ReadFile(filepath.Join("testdata", "nfe_normal_ouro.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(xml, ouro) {
		t.Fatalf("o XML da nota normal mudou:\n%s", xml)
	}
}

// No perfil exclusivo a NF-e vai à SVRS em qualquer UF (autorização, consulta, evento e status); a loja normal e a NFC-e não mudam.
func TestURLServicoPerfilExclusivoVaiParaSVRS(t *testing.T) {
	for _, uf := range []string{"BA", "SP", "MG", "AC"} {
		for _, servico := range []string{"Autorizacao", "RetAutorizacao", "Consulta", "Evento", "Status"} {
			esperado, err := URLServico("AC", fiscal.Homologacao, 55, servico, "") // AC já é SVRS
			if err != nil {
				t.Fatal(err)
			}
			got, err := URLServicoPerfil(uf, fiscal.Homologacao, 55, servico, "", true)
			if err != nil || got != esperado {
				t.Fatalf("%s/%s: %q, %v (esperado SVRS %q)", uf, servico, got, err, esperado)
			}
		}
	}
	normal, _ := URLServico("BA", fiscal.Homologacao, 55, "Autorizacao", "")
	svrs, _ := URLServicoPerfil("BA", fiscal.Homologacao, 55, "Autorizacao", "", true)
	if normal == svrs {
		t.Fatal("a BA normal não pode ir à SVRS")
	}
	if via, _ := URLServicoPerfil("BA", fiscal.Homologacao, 55, "Autorizacao", "", false); via != normal {
		t.Fatal("perfil normal tem de coincidir com URLServico")
	}
	nac, _ := URLServico("BA", fiscal.Homologacao, 55, "Distribuicao", "")
	if got, _ := URLServicoPerfil("BA", fiscal.Homologacao, 55, "Distribuicao", "", true); got != nac {
		t.Fatal("a distribuição segue no Ambiente Nacional")
	}
	nfce, _ := URLServico("BA", fiscal.Homologacao, 65, "Autorizacao", "")
	if got, _ := URLServicoPerfil("BA", fiscal.Homologacao, 65, "Autorizacao", "", true); got != nfce {
		t.Fatal("o perfil não muda a rota da NFC-e")
	}
}
