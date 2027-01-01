package sefaz

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"testing"
)

// X-08: a SEFAZ-BA apresenta o certificado SSL «AC Certisign ICP-Brasil SSL EV G4»,
// emitido pela AC-Raiz Brasileira v10, que não vem no repositório do sistema. Sem
// essas raízes, toda chamada real falhava no TLS («falha de comunicação com SEFAZ»).
func TestClienteSEFAZBAConexao(t *testing.T) {
	pool, err := raizesTLS()
	if err != nil {
		t.Fatal(err)
	}
	var ev *x509.Certificate
	if err := percorrerICP(arquivoICP, func(c *x509.Certificate, raiz bool) {
		if !raiz && c.Subject.CommonName == "AC Certisign ICP-Brasil SSL EV G4" {
			ev = c
		}
	}); err != nil {
		t.Fatal(err)
	}
	if ev == nil {
		t.Fatal("AC SSL EV G4 ausente do pacote ICP-Brasil")
	}
	if _, err := ev.Verify(x509.VerifyOptions{Roots: pool}); err != nil {
		t.Fatalf("AC da SEFAZ-BA não encadeia nas raízes do cliente: %v", err)
	}
	if sistema, err := x509.SystemCertPool(); err == nil {
		if _, err := ev.Verify(x509.VerifyOptions{Roots: sistema}); err == nil {
			t.Log("o sistema já confia na ICP-Brasil; o teste continua válido")
		}
	}
	// Novo sem Raizes usa este pool; Raizes explícito (servidores falsos dos testes) prevalece.
	c, err := Novo(Config{UF: "BA", Ambiente: 2, Modelo: 55, Certificado: certificadoTeste(t)})
	if err != nil {
		t.Fatal(err)
	}
	tr := c.http.Transport.(*http.Transport)
	if tr.TLSClientConfig.RootCAs != pool {
		t.Fatal("Novo sem Raizes deve usar as raízes do sistema mais as da ICP-Brasil")
	}
	// O IIS da SEFAZ-BA recusa HTTP/2 (HTTP_1_1_REQUIRED) e pede o A1 por renegociação.
	if tr.Protocols == nil || tr.Protocols.HTTP2() || !tr.Protocols.HTTP1() {
		t.Fatal("o cliente SOAP deve usar somente HTTP/1.1")
	}
	if tr.TLSClientConfig.Renegotiation != tls.RenegotiateOnceAsClient {
		t.Fatal("o cliente deve aceitar uma renegociação TLS para apresentar o A1")
	}
	proprio := x509.NewCertPool()
	c, err = Novo(Config{UF: "BA", Ambiente: 2, Modelo: 55, Certificado: certificadoTeste(t), Raizes: proprio})
	if err != nil {
		t.Fatal(err)
	}
	if c.http.Transport.(*http.Transport).TLSClientConfig.RootCAs != proprio {
		t.Fatal("Raizes explícito deve prevalecer")
	}
}
