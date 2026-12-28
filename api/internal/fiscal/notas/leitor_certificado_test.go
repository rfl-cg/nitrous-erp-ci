package notas

import (
	"context"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/limite"
)

func TestLeitorA1ConcorrenciaECancelamento(t *testing.T) {
	var ativos, pico atomic.Int32
	entrou := make(chan struct{}, 12)
	libera := make(chan struct{})
	l := leitorA1{limite.NovoSemaforo(leiturasA1Simultaneas), func([]byte, string) (*sefaz.Certificado, error) {
		n := ativos.Add(1)
		for p := pico.Load(); n > p; p = pico.Load() {
			if pico.CompareAndSwap(p, n) {
				break
			}
		}
		entrou <- struct{}{}
		<-libera
		ativos.Add(-1)
		return nil, nil
	}}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if _, err := l.carregar(context.Background(), nil, ""); err != nil {
				t.Error(err)
			}
		})
	}
	for range leiturasA1Simultaneas {
		<-entrou
	}
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()
	if _, err := l.carregar(ctx, nil, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelamento: %v", err)
	}
	close(libera)
	wg.Wait()
	if got := pico.Load(); got != leiturasA1Simultaneas {
		t.Fatalf("pico de leituras: %d", got)
	}
	if got := ativos.Load(); got != 0 {
		t.Fatalf("leituras restantes: %d", got)
	}
	// A vaga continua utiliz?vel depois do cancelamento e de um erro do leitor.
	l.decodificar = func([]byte, string) (*sefaz.Certificado, error) { return nil, errors.New("sintético") }
	for range 3 {
		if _, err := l.carregar(context.Background(), nil, ""); err == nil {
			t.Fatal("esperava erro sintético")
		}
	}
}

func TestDocumentoCertificadoCNAlfanumericoESANPrioritario(t *testing.T) {
	c := &x509.Certificate{Subject: pkix.Name{CommonName: "EMPRESA TESTE:12ABC34501DE35"}}
	if got := documentoCertificado(c); got != "12ABC34501DE35" {
		t.Fatalf("CN alfanumérico: %q", got)
	}
	marshal := func(v any) []byte {
		b, err := asn1.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	valor := marshal(asn1.RawValue{Tag: asn1.TagPrintableString, Bytes: []byte("12345678000195")})
	oid := marshal(asn1.ObjectIdentifier{2, 16, 76, 1, 3, 3})
	outro := marshal(asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: append(oid, marshal(asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: valor})...)})
	san := marshal(asn1.RawValue{Tag: asn1.TagSequence, IsCompound: true, Bytes: outro})
	c.Extensions = []pkix.Extension{{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Value: san}}
	if got := documentoCertificado(c); got != "12345678000195" {
		t.Fatalf("SAN deve ganhar do CN divergente: %q", got)
	}
}
