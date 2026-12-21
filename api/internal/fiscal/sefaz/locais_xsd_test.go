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

// X-39 (NT 2026.007 v1.11): retirada e entrega passam no esquema oficial, na ordem do XSD (dest, retirada, entrega, autXML, det).
func TestXSDOficialLocaisRetiradaEntrega(t *testing.T) {
	c, chamadas := clienteOficial(t, 55, ConfigNFCe{})
	ender := fiscal.Endereco{Logradouro: "Av Armazem", Numero: "500", Complemento: "Galpao 2", Bairro: "Distrito", CodigoMunicipio: "3509502", Municipio: "CAMPINAS", UF: "SP", CEP: "13000000", Telefone: "1930000000"}
	cnpj := &fiscal.LocalNota{Documento: "11222333000181", Nome: "ARMAZEM LTDA", IE: "111222333444", Email: "armazem@nitrous.test", Endereco: ender}
	cpf := &fiscal.LocalNota{Documento: "52998224725", Endereco: ender}
	semIE := &fiscal.LocalNota{Documento: "11222333000181", Endereco: ender}
	casos := []struct {
		nome              string
		retirada, entrega *fiscal.LocalNota
	}{
		{"retirada_so", cnpj, nil},
		{"entrega_so", nil, cnpj},
		{"os_dois", semIE, cnpj},
		{"cpf_e_cnpj", cpf, semIE},
		{"entrega_cpf_sem_ie", nil, cpf},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaTeste()
			n.Retirada, n.Entrega = cs.retirada, cs.entrega
			n.AutorizadosXML = []string{"11222333000181"}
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
			var ordem []string
			for _, e := range d.FindElement("//infNFe").ChildElements() {
				if e.Tag != "det" || len(ordem) == 0 || ordem[len(ordem)-1] != "det" {
					ordem = append(ordem, e.Tag)
				}
			}
			esperado := []string{"ide", "emit", "dest"}
			if cs.retirada != nil {
				esperado = append(esperado, "retirada")
			}
			if cs.entrega != nil {
				esperado = append(esperado, "entrega")
			}
			esperado = append(esperado, "autXML", "det", "total", "transp", "pag")
			if got := strings.Join(ordem, ","); !strings.HasPrefix(got, strings.Join(esperado, ",")) {
				t.Fatalf("ordem dos elementos = %s, esperado começando por %s", got, strings.Join(esperado, ","))
			}
			for _, g := range []struct {
				nome  string
				local *fiscal.LocalNota
			}{{"retirada", cs.retirada}, {"entrega", cs.entrega}} {
				e := d.FindElement("//infNFe/" + g.nome)
				if (e != nil) != (g.local != nil) {
					t.Fatalf("grupo %s presente=%v, esperado %v", g.nome, e != nil, g.local != nil)
				}
				if e == nil {
					continue
				}
				doc := "CNPJ"
				if len(g.local.Documento) == 11 {
					doc = "CPF"
				}
				if x := e.SelectElement(doc); x == nil || x.Text() != g.local.Documento {
					t.Fatalf("%s/%s ausente ou diferente: %s", g.nome, doc, xml)
				}
				if ie := e.SelectElement("IE"); (ie != nil) != (g.local.IE != "") {
					t.Fatalf("%s/IE presente=%v, esperado %v", g.nome, ie != nil, g.local.IE != "")
				}
			}
		})
	}
}

// A nota sem local sai idêntica à de antes: nenhum grupo retirada/entrega.
func TestLocaisAusentesNaoGeramGrupo(t *testing.T) {
	xml, _, err := GerarXML(notaTeste())
	if err != nil {
		t.Fatal(err)
	}
	if s := string(xml); strings.Contains(s, "<retirada") || strings.Contains(s, "<entrega") {
		t.Fatalf("nota sem local gerou grupo: %s", s)
	}
}

func TestLocaisInvalidosNaoGeramXML(t *testing.T) {
	n := notaTeste()
	n.Retirada = &fiscal.LocalNota{Documento: "11222333000182", Endereco: notaTeste().Emitente.Endereco}
	if _, _, err := GerarXML(n); err == nil || !strings.Contains(err.Error(), "Local de retirada") {
		t.Fatalf("CNPJ com DV errado devia barrar antes de montar o XML: %v", err)
	}
}

// Local igual ao emitente (retirada) ou ao destinatário (entrega): não barra a nota e o grupo não é gerado (NT 2026.007: só quando diferente).
func TestLocaisIguaisNaoSaemNoXML(t *testing.T) {
	n := notaTeste()
	n.Retirada = &fiscal.LocalNota{Documento: n.Emitente.CNPJ, Endereco: n.Emitente.Endereco}
	n.Entrega = &fiscal.LocalNota{Documento: n.Destinatario.Documento, Endereco: *n.Destinatario.Endereco}
	xml, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(xml); strings.Contains(s, "<retirada") || strings.Contains(s, "<entrega") {
		t.Fatalf("local igual gerou grupo: %s", s)
	}
}

// Nota sem local: o XML é byte a byte o de antes da X-39 (golden gerado com o xml.go da main, sem a serialização dos locais).
func TestNotaSemLocaisIdenticaAoGolden(t *testing.T) {
	xml, _, err := GerarXML(notaTeste())
	if err != nil {
		t.Fatal(err)
	}
	arq := filepath.Join("testdata", "nfe_sem_locais.golden.xml")
	if os.Getenv("ATUALIZAR_GOLDEN") != "" {
		if err := os.WriteFile(arq, xml, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	esperado, err := os.ReadFile(arq)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(xml, esperado) {
		t.Fatalf("o XML da nota sem local mudou:\n%s", xml)
	}
}
