package webhooks

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/rede"
)

const (
	txtDNS         = "Não foi possível encontrar o endereço (DNS)."
	txtTLS         = "Falha no certificado TLS do destino."
	txtConexao     = "Falha de conexão com o destino."
	txtInterno     = "Destino bloqueado: o endereço aponta para a rede interna."
	txtInterrompid = "Envio interrompido."
)

// pega faz a chamada e devolve o erro que o cliente HTTP de verdade devolveu (url.Error com a causa dentro).
func pega(t *testing.T, c *http.Client, alvo string) error {
	t.Helper()
	resp, err := c.Get(alvo)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("GET %s deu certo; esperava erro", alvo)
	}
	return err
}

// TestTextoDoErroPorTipo (ROB-54): o aviso sai do tipo do erro, nos erros que a biblioteca devolve de verdade, e não da frase.
func TestTextoDoErroPorTipo(t *testing.T) {
	limite := 5 * time.Second
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()

	raiz := x509.NewCertPool()
	raiz.AddCert(srv.Certificate())
	porta := srv.Listener.Addr().(*net.TCPAddr).Port

	// exigeCert recusa quem chega sem certificado de cliente: o alerta TLS vem do servidor («remote error: tls: …»).
	exigeCert := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	exigeCert.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	exigeCert.StartTLS()
	defer exigeCert.Close()

	http1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer http1.Close()

	casos := []struct {
		nome string
		err  error
		quer string
	}{
		{"autoridade desconhecida (cliente sem a raiz do servidor)", pega(t, &http.Client{Timeout: limite}, srv.URL), txtTLS},
		{"host errado (certificado vale para 127.0.0.1, a chamada é por localhost)",
			pega(t, &http.Client{Timeout: limite, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: raiz}}}, fmt.Sprintf("https://localhost:%d", porta)), txtTLS},
		{"alerta TLS do servidor (certificado de cliente exigido)",
			pega(t, &http.Client{Timeout: limite, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}, exigeCert.URL), txtTLS},
		// «server gave HTTP response to HTTPS client» não cita TLS nem certificado: sempre foi «Falha de conexão» e continua.
		{"HTTP puro numa chamada https", pega(t, &http.Client{Timeout: limite}, "https://"+strings.TrimPrefix(http1.URL, "http://")), txtConexao},

		{"UnknownAuthorityError", &url.Error{Op: "Get", URL: "https://x", Err: x509.UnknownAuthorityError{}}, txtTLS},
		{"HostnameError", &url.Error{Op: "Get", URL: "https://x", Err: x509.HostnameError{Certificate: &x509.Certificate{}, Host: "x"}}, txtTLS},
		{"certificado vencido", &url.Error{Op: "Get", URL: "https://x", Err: x509.CertificateInvalidError{Cert: &x509.Certificate{}, Reason: x509.Expired}}, txtTLS},
		{"violação de restrição", &url.Error{Op: "Get", URL: "https://x", Err: x509.ConstraintViolationError{}}, txtTLS},
		{"CertificateVerificationError", &url.Error{Op: "Get", URL: "https://x", Err: &tls.CertificateVerificationError{Err: errors.New("outra frase")}}, txtTLS},
		{"alerta TLS (AlertError)", &url.Error{Op: "Get", URL: "https://x", Err: tls.AlertError(42)}, txtTLS},
		{"erro interno de crypto/tls sem tipo (texto antigo)", &url.Error{Op: "Get", URL: "https://x", Err: errors.New("tls: server selected unsupported protocol version 301")}, txtTLS},

		{"nome não resolvido (nosso resolvedor)", &url.Error{Op: "Get", URL: "https://x", Err: rede.ErrEnderecoNaoEncontrado}, txtDNS},
		{"DNSError da biblioteca", &url.Error{Op: "Get", URL: "https://x", Err: &net.DNSError{Err: "no such host", Name: "x", IsNotFound: true}}, txtDNS},
		{"DNS dentro de outro embrulho", fmt.Errorf("enviar: %w", &url.Error{Op: "Get", URL: "https://x", Err: rede.ErrEnderecoNaoEncontrado}), txtDNS},

		{"texto antigo de DNS sem tipo cai em falha de conexão", errors.New("não foi possível encontrar o host"), txtConexao},
		{"texto «certificate» sem tipo cai em falha de conexão", errors.New("x certificate y"), txtConexao},
		{"recusa de conexão", &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, txtConexao},

		{"destino interno", &url.Error{Op: "Get", URL: "https://x", Err: rede.ErrDestinoInterno}, txtInterno},
		{"cancelado", context.Canceled, txtInterrompid},
		{"prazo", context.DeadlineExceeded, "Sem resposta: tempo esgotado em 5s."},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := textoDoErro(c.err, limite); got != c.quer {
				t.Errorf("textoDoErro(%v) = %q, esperava %q", c.err, got, c.quer)
			}
		})
	}
}
