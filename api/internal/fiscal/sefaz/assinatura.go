package sefaz

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
)

const (
	nsXMLDSig    = "http://www.w3.org/2000/09/xmldsig#"
	algC14N      = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	algEnveloped = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
	algRSASHA1   = "http://www.w3.org/2000/09/xmldsig#rsa-sha1"
	algSHA1      = "http://www.w3.org/2000/09/xmldsig#sha1"
)

// ErrAssinatura é o erro de VerificarAssinatura: a assinatura do XML não confere (digest, RSA, estrutura ou certificado).
var ErrAssinatura = errors.New("assinatura digital do XML não confere")

func falhaAssinatura(f string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrAssinatura, fmt.Sprintf(f, a...))
}

// VerificarAssinatura é a autoverificação do que o Nitrous assina (X-18): confere a Signature do documento que contém o elemento
// `elemento` (infNFe, infEvento, infInut, infDPS ou infPedReg) como a SEFAZ conferiria. O XML pode ser o documento assinado, um
// enviNFe/envEvento (o lote que vai ao ar) ou um nfeProc (o que se grava): o elemento é achado em qualquer lugar da árvore.
//
// Confere: a Signature é filha do mesmo pai do elemento (única); o SignedInfo usa C14N 1.0, RSA-SHA1 e a referência «#Id» do
// elemento, com as transformações enveloped + C14N; o digest do elemento canonicalizado (fora do nfeProc/envio, com os namespaces
// herdados) bate com o DigestValue; o RSA-SHA1 do SignedInfo bate com o SignatureValue usando a chave do X509Certificate embutido,
// que tem de ser a do certificado `esperado` (quando informado). Não valida cadeia ICP-Brasil (X-25).
func VerificarAssinatura(xml []byte, elemento string, esperado *x509.Certificate) error {
	d := etree.NewDocument()
	if err := d.ReadFromBytes(xml); err != nil {
		return falhaAssinatura("XML ilegível")
	}
	if d.Root() == nil {
		return falhaAssinatura("XML sem raiz")
	}
	achados := d.Root().FindElements(".//" + elemento)
	if d.Root().Tag == elemento {
		achados = append([]*etree.Element{d.Root()}, achados...)
	}
	if len(achados) != 1 {
		return falhaAssinatura("esperava um %s e há %d no XML", elemento, len(achados))
	}
	_, err := verificarElementoAssinado(achados[0], esperado, perfilEmitido, "")
	return err
}

// VerificarAssinaturaEstrita é o perfil estrito da adoção do XML da outra chave (X-09d): `nfe` é o NFe remontado (infNFe e Signature
// como filhos diretos) e `id` o Id exigido do infNFe («NFe»+chave). Além do que VerificarAssinatura confere, exige o certificado
// `esperado` (nunca nil), o Id e a referência exatamente iguais a `id`, só RSA-SHA1/SHA-1, atributos só os do leiaute e
// os grupos do XMLDSig com exatamente os filhos do leiaute, na ordem, sem nada a mais.
func VerificarAssinaturaEstrita(nfe *etree.Element, id string, esperado *x509.Certificate) error {
	if esperado == nil {
		return falhaAssinatura("o certificado da loja não está disponível para conferir a assinatura")
	}
	infs := nfe.SelectElements("infNFe")
	if len(infs) != 1 {
		return falhaAssinatura("esperava um infNFe e há %d no XML", len(infs))
	}
	_, err := verificarElementoAssinado(infs[0], esperado, perfilEstrito, id)
	return err
}

// perfilAssinatura escolhe o rigor de verificarElementoAssinado.
type perfilAssinatura int

const (
	perfilEmitido  perfilAssinatura = iota // o que o Nitrous assina (X-18): RSA-SHA1/SHA-1
	perfilRecebido                         // XML de terceiros (X-25): aceita SHA-256 e confere a estrutura do XMLDSig
	perfilEstrito                          // adoção da outra chave (X-09d): emitido + estrutura exata e Id esperado
)

func verificarElementoAssinado(el *etree.Element, esperado *x509.Certificate, perfil perfilAssinatura, idEsperado string) (*x509.Certificate, error) {
	recebido := perfil == perfilRecebido
	estrito := perfil == perfilEstrito
	elemento := el.Tag
	id := el.SelectAttrValue("Id", "")
	pai := el.Parent()
	if id == "" || pai == nil {
		return nil, falhaAssinatura("%s sem Id ou sem elemento pai", elemento)
	}
	if estrito && id != idEsperado {
		return nil, falhaAssinatura("o Id de %s não é o esperado (%s)", elemento, idEsperado)
	}
	// O etree lê o primeiro atributo de nome local Id e o encoding/xml dos leitores, o último: exija um só, em qualquer espaço de nomes.
	ids := 0
	for _, a := range el.Attr {
		if a.Key == "Id" {
			ids++
		}
	}
	if ids != 1 {
		return nil, falhaAssinatura("%s deve ter um único atributo Id e tem %d", elemento, ids)
	}
	var sigs []*etree.Element
	for _, f := range pai.ChildElements() {
		if f.Tag == "Signature" {
			sigs = append(sigs, f)
		}
	}
	if len(sigs) != 1 {
		return nil, falhaAssinatura("esperava uma Signature junto de %s e há %d", elemento, len(sigs))
	}

	// O documento assinado é reconstruído sozinho (fora do nfeProc/enviNFe), herdando os namespaces declarados nos ancestrais:
	// é nele que o digest e o SignedInfo são canonicalizados, como a SEFAZ faz ao receber o NFe.
	isolado := etree.NewDocument()
	raiz := pai.Copy()
	for a := pai.Parent(); a != nil; a = a.Parent() {
		for _, at := range a.Attr {
			if (at.Space == "" && at.Key == "xmlns") || at.Space == "xmlns" {
				if raiz.SelectAttr(at.FullKey()) == nil {
					raiz.CreateAttr(at.FullKey(), at.Value)
				}
			}
		}
	}
	isolado.SetRoot(raiz)
	var elI *etree.Element
	for i, f := range pai.ChildElements() {
		if f == el {
			elI = raiz.ChildElements()[i]
			break
		}
	}
	var sig *etree.Element
	for _, f := range raiz.ChildElements() {
		if f.Tag == "Signature" {
			sig = f
		}
	}
	if sig == nil || elI == nil {
		return nil, falhaAssinatura("não foi possível isolar o documento assinado")
	}
	if sig.NamespaceURI() != nsXMLDSig {
		return nil, falhaAssinatura("a Signature não está no namespace do XMLDSig")
	}
	if (recebido || estrito) && !estruturaDSig(sig) {
		return nil, falhaAssinatura("elementos do XMLDSig duplicados ou em namespace incorreto")
	}
	if estrito && !estruturaExata(sig) {
		return nil, falhaAssinatura("a Signature não tem exatamente a estrutura e os atributos do leiaute da NF-e")
	}
	si, sv, ki := sig.SelectElement("SignedInfo"), sig.SelectElement("SignatureValue"), sig.SelectElement("KeyInfo")
	if si == nil || sv == nil || ki == nil {
		return nil, falhaAssinatura("Signature sem SignedInfo, SignatureValue ou KeyInfo")
	}
	cm, sm, ref := si.SelectElement("CanonicalizationMethod"), si.SelectElement("SignatureMethod"), si.SelectElement("Reference")
	if cm == nil || sm == nil || ref == nil || len(si.SelectElements("Reference")) != 1 {
		return nil, falhaAssinatura("SignedInfo fora do padrão da NF-e")
	}
	hashRSA := crypto.SHA1
	metodoRSA := sm.SelectAttrValue("Algorithm", "")
	if recebido && metodoRSA == "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256" {
		hashRSA = crypto.SHA256
	} else if metodoRSA != algRSASHA1 {
		return nil, falhaAssinatura("algoritmo não suportado (esperado RSA-SHA1 ou RSA-SHA256 nos XMLs recebidos)")
	}
	if cm.SelectAttrValue("Algorithm", "") != algC14N {
		return nil, falhaAssinatura("a assinatura deve usar C14N 1.0")
	}
	if ref.SelectAttrValue("URI", "") != "#"+id {
		return nil, falhaAssinatura("a assinatura não referencia o Id do elemento fiscal")
	}
	tr := ref.SelectElement("Transforms")
	if tr == nil {
		return nil, falhaAssinatura("referência sem transformações")
	}
	ts := tr.SelectElements("Transform")
	if len(ts) != 2 || ts[0].SelectAttrValue("Algorithm", "") != algEnveloped || ts[1].SelectAttrValue("Algorithm", "") != algC14N {
		return nil, falhaAssinatura("a referência deve usar as transformações enveloped-signature e C14N")
	}
	hashDigest := crypto.SHA1
	dm := ref.SelectElement("DigestMethod")
	if dm == nil {
		return nil, falhaAssinatura("referência sem DigestMethod")
	}
	metodoDigest := dm.SelectAttrValue("Algorithm", "")
	if recebido && metodoDigest == "http://www.w3.org/2001/04/xmlenc#sha256" {
		hashDigest = crypto.SHA256
	} else if metodoDigest != algSHA1 {
		return nil, falhaAssinatura("algoritmo de digest não suportado")
	}
	dv := ref.SelectElement("DigestValue")
	if dv == nil {
		return nil, falhaAssinatura("referência sem DigestValue")
	}

	// Digest do elemento referenciado (a Signature é irmã dele: a transformação enveloped não tira nada).
	canon, err := dsig.MakeC14N10RecCanonicalizer().Canonicalize(elI)
	if err != nil {
		return nil, falhaAssinatura("não foi possível canonicalizar %s", elemento)
	}
	if base64.StdEncoding.EncodeToString(digestAssinatura(hashDigest, canon)) != semEspacos(dv.Text()) {
		return nil, falhaAssinatura("o digest de %s não confere (o conteúdo foi alterado depois de assinar)", elemento)
	}

	// Certificado embutido e RSA do SignedInfo.
	xc := ki.FindElement("./X509Data/X509Certificate")
	if xc == nil {
		return nil, falhaAssinatura("KeyInfo sem X509Certificate")
	}
	der, err := base64.StdEncoding.DecodeString(semEspacos(xc.Text()))
	if err != nil {
		return nil, falhaAssinatura("certificado embutido ilegível")
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, falhaAssinatura("certificado embutido ilegível")
	}
	pub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, falhaAssinatura("o certificado embutido não é RSA")
	}
	if esperado != nil {
		esp, ok := esperado.PublicKey.(*rsa.PublicKey)
		if !ok || !pub.Equal(esp) {
			return nil, falhaAssinatura("o certificado embutido não é o A1 da loja")
		}
	}
	valor, err := base64.StdEncoding.DecodeString(semEspacos(sv.Text()))
	if err != nil {
		return nil, falhaAssinatura("SignatureValue ilegível")
	}
	cs, err := dsig.MakeC14N10RecCanonicalizer().Canonicalize(si)
	if err != nil {
		return nil, falhaAssinatura("não foi possível canonicalizar o SignedInfo")
	}
	if err := rsa.VerifyPKCS1v15(pub, hashRSA, digestAssinatura(hashRSA, cs), valor); err != nil {
		return nil, falhaAssinatura("o RSA do SignedInfo não confere")
	}
	return cert, nil
}

func semEspacos(s string) string { return strings.Join(strings.Fields(s), "") }

func digestAssinatura(alg crypto.Hash, dados []byte) []byte {
	if alg == crypto.SHA256 {
		h := sha256.Sum256(dados)
		return h[:]
	}
	h := sha1.Sum(dados)
	return h[:]
}

// estruturaDSig confere os filhos usados na verificação, inclusive quando
// têm prefixos e quando KeyInfo traz mais de um certificado na cadeia.
func estruturaDSig(sig *etree.Element) bool {
	grupos := []struct {
		pai    *etree.Element
		campos []string
	}{
		{sig, []string{"SignedInfo", "SignatureValue", "KeyInfo"}},
		{sig.SelectElement("SignedInfo"), []string{"CanonicalizationMethod", "SignatureMethod", "Reference"}},
		{sig.FindElement("./SignedInfo/Reference"), []string{"Transforms", "DigestMethod", "DigestValue"}},
		{sig.SelectElement("KeyInfo"), []string{"X509Data"}},
	}
	for _, grupo := range grupos {
		for _, campo := range grupo.campos {
			el := filhoUnico(grupo.pai, campo)
			if el == nil || el.NamespaceURI() != nsXMLDSig {
				return false
			}
			switch campo {
			case "CanonicalizationMethod", "SignatureMethod", "DigestMethod", "DigestValue", "SignatureValue":
				if len(el.ChildElements()) != 0 {
					return false
				}
			}
		}
	}
	for _, f := range sig.FindElement("./SignedInfo/Reference/Transforms").ChildElements() {
		if f.Tag != "Transform" || f.NamespaceURI() != nsXMLDSig || len(f.ChildElements()) != 0 {
			return false
		}
	}
	cert := sig.FindElement("./KeyInfo/X509Data/X509Certificate")
	return cert != nil && cert.NamespaceURI() == nsXMLDSig && len(cert.ChildElements()) == 0
}

// estruturaExata é o rigor do perfil estrito: cada grupo do XMLDSig tem exatamente os filhos do leiaute da NF-e, na ordem, e os
// únicos atributos permitidos são o xmlns da Signature e o URI da Reference.
func estruturaExata(sig *etree.Element) bool {
	exato := func(e *etree.Element, nomes ...string) bool {
		if e == nil {
			return false
		}
		filhos := e.ChildElements()
		if len(filhos) != len(nomes) {
			return false
		}
		for i, f := range filhos {
			if f.Tag != nomes[i] {
				return false
			}
		}
		return true
	}
	soAttr := func(e *etree.Element, permitidos ...string) bool {
		for _, a := range e.Attr {
			if a.Space == "" && a.Key == "xmlns" && e.Tag == "Signature" {
				continue
			}
			if a.Space != "" || !slices.Contains(permitidos, a.Key) {
				return false
			}
		}
		return true
	}
	si := sig.SelectElement("SignedInfo")
	ref := sig.FindElement("./SignedInfo/Reference")
	ki := sig.SelectElement("KeyInfo")
	if !exato(sig, "SignedInfo", "SignatureValue", "KeyInfo") || !exato(si, "CanonicalizationMethod", "SignatureMethod", "Reference") ||
		!exato(ref, "Transforms", "DigestMethod", "DigestValue") || !exato(ki, "X509Data") || !exato(ki.SelectElement("X509Data"), "X509Certificate") ||
		!exato(ref.SelectElement("Transforms"), "Transform", "Transform") {
		return false
	}
	return soAttr(sig) && soAttr(ref, "URI")
}
