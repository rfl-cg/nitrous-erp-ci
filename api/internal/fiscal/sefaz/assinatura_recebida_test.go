package sefaz

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
)

func assinarFiscalTeste(t testing.TB, chave *rsa.PrivateKey, doc []byte, cert *x509.Certificate, elemento string, hash crypto.Hash) []byte {
	t.Helper()
	d := etree.NewDocument()
	if err := d.ReadFromBytes(doc); err != nil {
		t.Fatal(err)
	}
	ctx, err := dsig.NewSigningContext(chave, [][]byte{cert.Raw})
	if err != nil {
		t.Fatal(err)
	}
	ctx.IdAttribute = "Id"
	ctx.Prefix = "ds"
	ctx.Hash = hash
	ctx.Canonicalizer = dsig.MakeC14N10RecCanonicalizer()
	sig, err := ctx.ConstructSignature(d.Root().SelectElement(elemento), true)
	if err != nil {
		t.Fatal(err)
	}
	d.Root().AddChild(sig)
	b, err := d.WriteToBytes()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAssinaturaRecebida(t *testing.T) {
	instante := time.Date(2024, 3, 10, 12, 0, 0, 0, time.UTC)
	cnpj := "11444777000161"
	chaveCA, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	chave, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	emitir := func(modelo, emissor *x509.Certificate, pub *rsa.PublicKey, chaveEmissor *rsa.PrivateKey) *x509.Certificate {
		t.Helper()
		der, err := x509.CreateCertificate(rand.Reader, modelo, emissor, pub, chaveEmissor)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return cert
	}
	modeloCA := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Raiz de teste"},
		NotBefore: instante.AddDate(-4, 0, 0), NotAfter: instante.AddDate(4, 0, 0),
		BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageCertSign,
	}
	raiz := emitir(modeloCA, modeloCA, &chaveCA.PublicKey, chaveCA)
	politica := func() (x509.VerifyOptions, error) {
		op := x509.VerifyOptions{Roots: x509.NewCertPool(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
		op.Roots.AddCert(raiz)
		return op, nil
	}
	marshal := func(v any) []byte {
		t.Helper()
		b, err := asn1.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	san := marshal([]asn1.RawValue{{Class: 2, Tag: 0, IsCompound: true, Bytes: append(
		marshal(oidICPCNPJ), marshal(asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal(cnpj)})...,
	)}})
	modelo := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Emitente de teste"},
		NotBefore: instante.AddDate(-2, 0, 0), NotAfter: instante.AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtraExtensions: []pkix.Extension{{Id: oidSAN, Value: san}},
	}
	cert := emitir(modelo, raiz, &chave.PublicKey, chaveCA)
	modelo.SerialNumber = big.NewInt(3)
	modelo.NotAfter = instante.AddDate(-1, 0, 0)
	vencido := emitir(modelo, raiz, &chave.PublicKey, chaveCA)
	// e-CPF: data de nascimento (8) + CPF (11) + NIS, RG e órgão emissor.
	cpf := "52998224725"
	sanCPF := marshal([]asn1.RawValue{{Class: 2, Tag: 0, IsCompound: true, Bytes: append(
		marshal(oidICPPessoa), marshal(asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal("01011980" + cpf + "00000000000000000000000000SSPBA")})...,
	)}})
	modelo.SerialNumber = big.NewInt(4)
	modelo.NotAfter = instante.AddDate(1, 0, 0)
	modelo.ExtraExtensions = []pkix.Extension{{Id: oidSAN, Value: sanCPF}}
	certCPF := emitir(modelo, raiz, &chave.PublicKey, chaveCA)

	nfe := []byte(`<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFeTeste"><ide><dhEmi>2024-03-10T09:00:00-03:00</dhEmi></ide><emit><CNPJ>` + cnpj + `</CNPJ></emit><total>100.00</total></infNFe></NFe>`)
	nfse := []byte(`<NFSe xmlns="http://www.sped.fazenda.gov.br/nfse"><infNFSe Id="NFSTeste"><dhProc>2024-03-10T09:00:00-03:00</dhProc><emit><CNPJ>` + cnpj + `</CNPJ></emit></infNFSe></NFSe>`)
	assinar := func(doc []byte, cert *x509.Certificate, elemento string, hash crypto.Hash) []byte {
		return assinarFiscalTeste(t, chave, doc, cert, elemento, hash)
	}
	assinado := assinar(nfe, cert, "infNFe", crypto.SHA1)
	proc := append(append([]byte(`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe">`), assinado...), []byte("</nfeProc>")...)
	// Acrescenta um elemento dentro da NF-e, depois da assinatura, sem tocar no infNFe assinado.
	injetar := func(doc []byte, trecho string) []byte {
		i := bytes.LastIndex(doc, []byte("</NFe>"))
		return append(append(append([]byte{}, doc[:i]...), trecho...), doc[i:]...)
	}
	// O espaço y fica na raiz: o goxmldsig canonicaliza o SignedInfo com os namespaces do elemento assinado.
	idRepetido := func(doc []byte, elemento, id string) []byte {
		doc = bytes.Replace(doc, []byte(` xmlns="`), []byte(` xmlns:y="urn:y" xmlns="`), 1)
		return bytes.Replace(doc, []byte(`<`+elemento+` Id="`+id+`">`), []byte(`<`+elemento+` Id="`+id+`" y:Id="B">`), 1)
	}
	// Controle: um atributo qualificado que não é Id não atrapalha a assinatura.
	outroAtributo := bytes.Replace(idRepetido(nfe, "infNFe", "NFeTeste"), []byte(`y:Id="B"`), []byte(`y:z="B"`), 1)
	aninhada := `<NFe><infNFe Id="NFeFalsa"><ide><nNF>99999</nNF></ide><total>1.00</total></infNFe></NFe>`
	nfeCPF := bytes.Replace(nfe, []byte("<CNPJ>"+cnpj+"</CNPJ>"), []byte("<CPF>"+cpf+"</CPF>"), 1)
	for _, caso := range []struct {
		nome, status string
		xml          []byte
		nfse         bool
	}{
		{"NF-e assinada", "valida", assinado, false},
		{"nfeProc assinado", "valida", proc, false},
		{"NFS-e com SHA-256", "valida", assinar(nfse, cert, "infNFSe", crypto.SHA256), true},
		{"digest adulterado", "invalida", bytes.Replace(assinado, []byte("100.00"), []byte("999.99"), 1), false},
		{"CNPJ divergente", "invalida", assinar(bytes.Replace(nfe, []byte(cnpj), []byte("11222333000181"), 1), cert, "infNFe", crypto.SHA1), false},
		{"vencido", "invalida", assinar(nfe, vencido, "infNFe", crypto.SHA1), false},
		{"sem assinatura", "sem_assinatura", nfe, false},
		{"filial com o certificado da matriz", "valida", assinar(bytes.Replace(nfe, []byte(cnpj), []byte("11444777000242"), 1), cert, "infNFe", crypto.SHA1), false},
		{"emitente CPF com o e-CPF do titular", "valida", assinar(nfeCPF, certCPF, "infNFe", crypto.SHA1), false},
		{"emitente CPF com outro e-CPF", "invalida", assinar(bytes.Replace(nfeCPF, []byte(cpf), []byte("11144477735"), 1), certCPF, "infNFe", crypto.SHA1), false},
		{"emitente CPF com e-CNPJ", "identidade_nao_verificada", assinar(nfeCPF, cert, "infNFe", crypto.SHA1), false},
		{"NFS-e assinada pelo ambiente emissor", "valida", assinar(bytes.Replace(nfse, []byte(cnpj), []byte("11222333000181"), 1), cert, "infNFSe", crypto.SHA256), true},
		{"NF-e aninhada", "invalida", injetar(assinado, aninhada), false},
		{"NF-e aninhada no nfeProc", "invalida", append(append([]byte(`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe">`), injetar(assinado, aninhada)...), []byte("</nfeProc>")...), false},
		{"NF-e aninhada na assinatura", "invalida", bytes.Replace(assinado, []byte("</ds:Signature>"), []byte(aninhada+"</ds:Signature>"), 1), false},
		{"elemento inesperado na NF-e", "invalida", injetar(assinado, "<extra/>"), false},
		{"atributo qualificado que não é Id", "valida", assinar(outroAtributo, cert, "infNFe", crypto.SHA1), false},
		{"Id repetido em outro espaço de nomes", "invalida", assinar(idRepetido(nfe, "infNFe", "NFeTeste"), cert, "infNFe", crypto.SHA1), false},
		{"NFS-e com Id repetido", "invalida", assinar(idRepetido(nfse, "infNFSe", "NFSTeste"), cert, "infNFSe", crypto.SHA256), true},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			v := verificarRecebida(caso.xml, caso.nfse, politica)
			if v.Status != caso.status || v.Motivo == "" {
				t.Fatalf("esperava %s com motivo, veio %+v", caso.status, v)
			}
			if strings.Contains(caso.nome, "Id repetido") && !strings.Contains(v.Motivo, "único atributo Id") {
				t.Fatalf("o motivo deve citar o Id repetido: %+v", v)
			}
		})
	}
	if v := VerificarNFeRecebida(assinado); v.Status != "cadeia_nao_confiavel" {
		t.Fatalf("a raiz particular não deve ser confiável: %+v", v)
	}
}

func TestAssinaturaRecebidaCarregaICP(t *testing.T) {
	op, err := cadeiaICP()
	if err != nil {
		t.Fatal(err)
	}
	if op.Roots.Equal(x509.NewCertPool()) || op.Intermediates.Equal(x509.NewCertPool()) {
		t.Fatal("cadeia oficial sem raízes ou intermediários")
	}
}
