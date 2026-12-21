package rede

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// alertaRecebido imita o `alert` não exportado da crypto/tls: um uint8 dentro de `*net.OpError{Op: "remote error"}`.
type alertaRecebido uint8

func (a alertaRecebido) Error() string { return tls.AlertError(a).Error() }

func recebido(n uint8) error {
	return &url.Error{Op: "Get", URL: "https://x", Err: fmt.Errorf("banco: %w", &net.OpError{Op: "remote error", Err: alertaRecebido(n)})}
}

func TestAlertaTLSRecebidoPeloTipo(t *testing.T) {
	if c, ok := AlertaTLSRecebido(recebido(42)); !ok || c != 42 {
		t.Fatalf("alerta 42 embrulhado: %d %v", c, ok)
	}
	// tipo do alerta que a biblioteca trocou por algo que não é número: segue «recebido», sem código
	if c, ok := AlertaTLSRecebido(&net.OpError{Op: "remote error", Err: errors.New("outro")}); !ok || c != -1 {
		t.Fatalf("alerta sem código: %d %v", c, ok)
	}
	for nome, err := range map[string]error{
		"sem erro de rede":           errors.New("remote error: tls: bad certificate"), // só o texto: não é o tipo
		"dial":                       &net.OpError{Op: "dial", Err: errors.New("connection refused")},
		"alerta nosso":               &url.Error{Err: tls.AlertError(42)}, // enviado por nós, ao recusar o certificado DO SERVIDOR
		"verificação do certificado": &url.Error{Err: &tls.CertificateVerificationError{Err: errors.New("x")}},
	} {
		if _, ok := AlertaTLSRecebido(err); ok {
			t.Errorf("%s não é alerta recebido", nome)
		}
	}
}

func TestCertificadoRecusadoPeloServidorTabela(t *testing.T) {
	recusa := map[uint8]string{
		42: "bad_certificate", 43: "unsupported_certificate", 44: "certificate_revoked", 45: "certificate_expired",
		46: "certificate_unknown", 48: "unknown_ca", 113: "bad_certificate_status_response", 114: "bad_certificate_hash_value", 116: "certificate_required",
	}
	for n := 0; n < 256; n++ {
		_, quer := recusa[uint8(n)]
		if got := CertificadoRecusadoPeloServidor(recebido(uint8(n))); got != quer {
			t.Errorf("alerta %d (%v): %v, esperava %v", n, tls.AlertError(n), got, quer)
		}
	}
	for nome, err := range map[string]error{
		"nil-like: queda de rede":                &net.OpError{Op: "dial", Err: errors.New("connection refused")},
		"texto de alerta sem o tipo":             errors.New("remote error: tls: bad certificate"),
		"alerta nosso (certificado do servidor)": &url.Error{Err: tls.AlertError(42)},
		"certificado do servidor":                &tls.CertificateVerificationError{Err: errors.New("x509: certificate has expired")},
	} {
		if CertificadoRecusadoPeloServidor(err) {
			t.Errorf("%s não é recusa do nosso certificado", nome)
		}
	}
}

// Com um servidor TLS de verdade: sem certificado de cliente, o servidor manda o alerta e a crypto/tls o devolve no tipo que lemos.
func TestCertificadoRecusadoPeloServidorDeVerdade(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	defer srv.Close()

	cli := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err := cli.Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("o servidor exige certificado de cliente; esperava erro")
	}
	if c, ok := AlertaTLSRecebido(err); !ok || c != AlertaCertificadoExigido {
		t.Fatalf("alerta = %d %v (%v), esperava %d", c, ok, err, AlertaCertificadoExigido)
	}
	if !CertificadoRecusadoPeloServidor(err) {
		t.Fatalf("certificate_required é recusa do certificado: %v", err)
	}

	// certificado de cliente de outra autoridade: o servidor o recusa com um alerta de certificado
	verifica := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	verifica.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: x509.NewCertPool()}
	verifica.StartTLS()
	defer verifica.Close()
	cli = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, Certificates: srv.TLS.Certificates}}}
	resp, err = cli.Get(verifica.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("o servidor não conhece a autoridade do certificado de cliente; esperava erro")
	}
	if c, ok := AlertaTLSRecebido(err); !ok || !CertificadoRecusadoPeloServidor(err) {
		t.Fatalf("certificado de cliente de outra autoridade: alerta %d %v (%v)", c, ok, err)
	}

	// o servidor que o cliente não conhece é falha do certificado DELE, não recusa do nosso
	cli = &http.Client{Timeout: 5 * time.Second}
	resp, err = cli.Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("esperava erro de autoridade desconhecida")
	}
	if CertificadoRecusadoPeloServidor(err) {
		t.Fatalf("falha do certificado do servidor não é recusa do nosso: %v", err)
	}
}
