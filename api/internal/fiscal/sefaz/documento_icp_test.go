package sefaz

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"math/big"
	"testing"
	"time"
)

func TestDocumentoICP(t *testing.T) {
	otherName := func(oid asn1.ObjectIdentifier, valor string) []byte {
		val, _ := asn1.Marshal(asn1.RawValue{Tag: asn1.TagPrintableString, Bytes: []byte(valor)})
		oidB, _ := asn1.Marshal(oid)
		return mustMarshal(asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 0, IsCompound: true,
			Bytes: append(oidB, mustMarshal(asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 0, IsCompound: true, Bytes: val})...)})
	}
	gerar := func(nomes ...[]byte) *x509.Certificate {
		k, _ := rsa.GenerateKey(rand.Reader, 2048)
		var corpo []byte
		for _, n := range nomes {
			corpo = append(corpo, n...)
		}
		san, _ := asn1.Marshal(asn1.RawValue{Class: asn1.ClassUniversal, Tag: asn1.TagSequence, IsCompound: true, Bytes: corpo})
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "SEM DOCUMENTO NO NOME"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			ExtraExtensions: []pkix.Extension{{Id: oidSAN, Value: san}}}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := x509.ParseCertificate(der)
		return c
	}
	if got := DocumentoICP(gerar(otherName(oidICPCNPJ, "12345678000195"))); got != "12345678000195" {
		t.Fatalf("CNPJ: %q", got)
	}
	if got := DocumentoICP(gerar(otherName(oidICPPessoa, "01011990"+"52998224725"+"0000000000"))); got != "52998224725" {
		t.Fatalf("CPF: %q", got)
	}
	for _, doc := range []string{"12345678000196", "AAAAAAAAAAAAAA", "00000000000000", "1234567800019 ", "12ABC34501DE36"} {
		if got := DocumentoICP(gerar(otherName(oidICPCNPJ, doc))); got != "" {
			t.Fatalf("CNPJ inválido %q aceito: %q", doc, got)
		}
	}
	if got := DocumentoICP(gerar(otherName(oidICPCNPJ, "12ABC34501DE35"))); got != "12ABC34501DE35" {
		t.Fatalf("CNPJ alfanumérico: %q", got)
	}
	for _, doc := range []string{"52998224724", "AAAAAAAAAAA", "00000000000", "5299822472 "} {
		if got := DocumentoICP(gerar(otherName(oidICPPessoa, "01011990"+doc))); got != "" {
			t.Fatalf("CPF inválido %q aceito: %q", doc, got)
		}
	}

	if got := DocumentoICP(gerar()); got != "" {
		t.Fatalf("sem campos: %q", got)
	}
}

func mustMarshal(v any) []byte {
	b, err := asn1.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
