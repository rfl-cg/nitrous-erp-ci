package plataforma

// ROB-135: certificado TLS já vencido gera data (e alerta). Só loopback, com certificados montados no teste.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"
)

func TestValidadeVencidaSoLeCertificadoVencido(t *testing.T) {
	agora := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	ontem, amanha := agora.Add(-24*time.Hour), agora.Add(24*time.Hour)
	recusa := func(motivo error, certs ...*x509.Certificate) error {
		return &net.OpError{Op: "remote error", Err: &tls.CertificateVerificationError{UnverifiedCertificates: certs, Err: motivo}}
	}
	folha := &x509.Certificate{NotAfter: ontem}
	boa := &x509.Certificate{NotAfter: amanha}
	vencido := func(c *x509.Certificate) error { return x509.CertificateInvalidError{Cert: c, Reason: x509.Expired} }

	for nome, c := range map[string]struct {
		err  error
		quer time.Time
	}{
		"folha vencida":                  {recusa(vencido(folha), folha), ontem},
		"intermediário vencido":          {recusa(vencido(folha), boa, folha), ontem},
		"sem o certificado no motivo":    {recusa(vencido(nil), folha), ontem},
		"ainda não começou a valer":      {recusa(vencido(boa), boa), time.Time{}},
		"outro motivo":                   {recusa(x509.CertificateInvalidError{Cert: folha, Reason: x509.NotAuthorizedToSign}, folha), time.Time{}},
		"autoridade desconhecida":        {recusa(x509.UnknownAuthorityError{Cert: folha}, folha), time.Time{}},
		"sem certificados":               {recusa(vencido(folha)), time.Time{}},
		"falha que não é do certificado": {errors.New("connection refused"), time.Time{}},
	} {
		got, ok := validadeVencida(c.err, agora)
		if !got.Equal(c.quer) || ok == c.quer.IsZero() {
			t.Errorf("%s: %v %v, quer %v", nome, got, ok, c.quer)
		}
	}
}

// agoraTLS é o relógio do aperto de mão (tls.Config.Time): os certificados valem em relação a ele, não ao dia em que o teste roda.
// Fica no passado, porque validadeVencida compara a data do certificado vencido com o relógio real.
var agoraTLS = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

// servidorTLS sobe no loopback um servidor com um certificado autoassinado de «loja.nitrous.test» que vence em fim.
func servidorTLS(t *testing.T, fim time.Time) (string, *tls.Config) {
	t.Helper()
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	modelo := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "loja.nitrous.test"}, DNSNames: []string{"loja.nitrous.test"},
		NotBefore: fim.Add(-90 * 24 * time.Hour), NotAfter: fim,
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, &chave.PublicKey, chave)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: chave}}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			_ = conn.(*tls.Conn).Handshake()
			_ = conn.Close()
		}
	}()
	raizes := x509.NewCertPool()
	raizes.AddCert(cert)
	return l.Addr().String(), &tls.Config{ServerName: "loja.nitrous.test", RootCAs: raizes, MinVersion: tls.VersionTLS12, Time: func() time.Time { return agoraTLS }}
}

func TestLerValidadeTLSComCertificadoValidoEVencido(t *testing.T) {
	for nome, fim := range map[string]time.Time{
		"válido":  agoraTLS.Add(20 * 24 * time.Hour),
		"vencido": agoraTLS.Add(-time.Hour),
	} {
		endereco, cfg := servidorTLS(t, fim)
		if got, ok := lerValidadeTLS(endereco, cfg); !ok || !got.Equal(fim) {
			t.Errorf("%s: %v %v, quer %v", nome, got, ok, fim)
		}
	}
}

// Recusa que não é de validade continua «sem data»: nada passa a confiar no certificado.
func TestLerValidadeTLSNaoConfiaEmCertificadoDesconhecido(t *testing.T) {
	endereco, cfg := servidorTLS(t, agoraTLS.Add(20*24*time.Hour))
	cfg.RootCAs = x509.NewCertPool()
	if got, ok := lerValidadeTLS(endereco, cfg); ok || !got.IsZero() {
		t.Errorf("certificado sem autoridade conhecida: %v %v", got, ok)
	}
}
