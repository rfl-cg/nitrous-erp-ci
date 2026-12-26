package financeiro

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestLerCertificadoCortaAssuntoSemPartirLetra: o assunto do certificado corta em 120 bytes (ROB-33b). Um «ç» (2 bytes) na
// divisa não pode virar byte solto. ASCII até o limite passa igual.
func TestLerCertificadoCortaAssuntoSemPartirLetra(t *testing.T) {
	certPEM, chavePEM := certificadoDeTeste(t, strings.Repeat("a", 119)+"ç") // 121 bytes
	assunto, _, _, err := lerCertificado(certPEM, chavePEM)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("a", 119); assunto != want {
		t.Fatalf("assunto = %d bytes, esperava as 119 letras antes do «ç»", len(assunto))
	}
	if !utf8.ValidString(assunto) {
		t.Fatalf("assunto virou UTF-8 inválido: %q", assunto)
	}

	certPEM, chavePEM = certificadoDeTeste(t, strings.Repeat("b", 150))
	assunto, _, _, err = lerCertificado(certPEM, chavePEM)
	if err != nil {
		t.Fatal(err)
	}
	if assunto != strings.Repeat("b", 120) {
		t.Fatalf("ASCII: assunto = %d bytes, esperava 120", len(assunto))
	}
}

// certificadoDeTeste faz um certificado autoassinado com o nome comum dado e a chave dele, em PEM.
func certificadoDeTeste(t *testing.T, cn string) (certPEM, chavePEM string) {
	t.Helper()
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	modelo := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, &chave.PublicKey, chave)
	if err != nil {
		t.Fatal(err)
	}
	chaveDER, err := x509.MarshalECPrivateKey(chave)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: chaveDER}))
}
