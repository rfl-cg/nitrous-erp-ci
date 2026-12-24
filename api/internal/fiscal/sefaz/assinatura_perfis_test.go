package sefaz

import (
	"testing"

	"github.com/beevik/etree"
)

// TD-03 (X-09d): a verificação é uma só; o perfil estrito (adoção da outra chave) e o emitido recusam os mesmos ataques.
func TestVerificarAssinaturaPerfis(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	folha := c.cfg.Certificado.Folha()
	b := nfeAssinada(t, c)

	leia := func(x []byte) *etree.Element {
		t.Helper()
		d := etree.NewDocument()
		if err := d.ReadFromBytes(x); err != nil {
			t.Fatal(err)
		}
		return d.Root()
	}
	id := leia(b).SelectElement("infNFe").SelectAttrValue("Id", "")
	if id == "" {
		t.Fatal("infNFe sem Id")
	}
	ambos := func(nome string, mutar func(nfe *etree.Element), trecho string) {
		t.Helper()
		t.Run(nome, func(t *testing.T) {
			nfe := leia(b)
			mutar(nfe)
			doc := etree.NewDocument()
			doc.SetRoot(nfe)
			x, _ := doc.WriteToBytes()
			exigeFalha(t, VerificarAssinatura(x, "infNFe", folha), trecho)
			exigeFalha(t, VerificarAssinaturaEstrita(leia(x), id, folha), trecho)
		})
	}

	if err := VerificarAssinatura(b, "infNFe", folha); err != nil {
		t.Fatalf("emitido: %v", err)
	}
	if err := VerificarAssinaturaEstrita(leia(b), id, folha); err != nil {
		t.Fatalf("estrito: %v", err)
	}

	ambos("conteudo adulterado", func(n *etree.Element) { n.FindElement(".//vNF").SetText("11.00") }, "digest")
	ambos("SignatureValue adulterado", func(n *etree.Element) {
		sv := n.FindElement(".//SignatureValue")
		v := sv.Text()
		if v[0] == 'A' {
			sv.SetText("B" + v[1:])
		} else {
			sv.SetText("A" + v[1:])
		}
	}, "RSA")
	ambos("Reference trocada", func(n *etree.Element) {
		n.FindElement(".//Reference").CreateAttr("URI", "#NFe00000000000000000000000000000000000000009999")
	}, "não referencia")
	ambos("digest forjado", func(n *etree.Element) { n.FindElement(".//DigestValue").SetText("AAAAAAAAAAAAAAAAAAAAAAAAAAA=") }, "digest")
	ambos("signature wrapping: segundo infNFe", func(n *etree.Element) { n.AddChild(n.SelectElement("infNFe").Copy()) }, "esperava")
	ambos("signature wrapping: segunda Signature", func(n *etree.Element) { n.AddChild(n.SelectElement("Signature").Copy()) }, "esperava uma Signature junto de infNFe e há 2")
	ambos("sem Signature", func(n *etree.Element) { n.RemoveChild(n.SelectElement("Signature")) }, "esperava uma Signature junto de infNFe e há 0")
	ambos("outro certificado esperado embutido", func(n *etree.Element) {
		n.FindElement(".//X509Certificate").SetText("AAAA")
	}, "certificado embutido ilegível")

	ambos("digest SHA-256 recusado", func(n *etree.Element) {
		n.FindElement(".//DigestMethod").CreateAttr("Algorithm", "http://www.w3.org/2001/04/xmlenc#sha256")
	}, "algoritmo de digest não suportado")

	// Só o estrito: certificado esperado obrigatório, Id esperado e estrutura exata.
	exigeFalha(t, VerificarAssinaturaEstrita(leia(b), id, nil), "certificado da loja")
	exigeFalha(t, VerificarAssinaturaEstrita(leia(b), "NFe00000000000000000000000000000000000000009999", folha), "Id de infNFe")
	extra := leia(b)
	extra.SelectElement("Signature").CreateElement("Object")
	exigeFalha(t, VerificarAssinaturaEstrita(extra, id, folha), "exatamente a estrutura")
	// Transform a mais, filhos do SignedInfo fora de ordem e Id duplicado (em qualquer espaço de nomes).
	tr := leia(b)
	tr.FindElement(".//Transforms").CreateElement("Transform").CreateAttr("Algorithm", algC14N)
	exigeFalha(t, VerificarAssinaturaEstrita(tr, id, folha), "exatamente a estrutura")
	ord := leia(b)
	si := ord.FindElement(".//SignedInfo")
	cm := si.SelectElement("CanonicalizationMethod")
	si.RemoveChild(cm)
	si.AddChild(cm)
	exigeFalha(t, VerificarAssinaturaEstrita(ord, id, folha), "exatamente a estrutura")
	dup := leia(b)
	dup.SelectElement("infNFe").CreateAttr("x:Id", id)
	exigeFalha(t, VerificarAssinaturaEstrita(dup, id, folha), "único atributo Id")
	attr := leia(b)
	attr.FindElement(".//Reference").CreateAttr("Id", "x")
	exigeFalha(t, VerificarAssinaturaEstrita(attr, id, folha), "exatamente a estrutura")
}
