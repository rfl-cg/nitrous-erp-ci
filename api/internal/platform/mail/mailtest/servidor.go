// Package mailtest tem um servidor SMTP falso para os testes: nunca envia nada para fora, só guarda o que recebe.
package mailtest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"
)

// Recebida é uma mensagem aceita pelo servidor.
type Recebida struct {
	De, Para, Dados string
	Usuario, Senha  string // preenchidos quando houve AUTH PLAIN
	ViaTLS          bool
}

type Opcoes struct {
	TLSImplicito bool          // TLS desde o início (porta 465)
	STARTTLS     bool          // oferece STARTTLS
	ExigeAuth    string        // "usuario:senha"; vazio = não pede autenticação
	Atraso       time.Duration // espera antes de cumprimentar (simula servidor lento)
	RecusaRcpt   bool          // responde 550 ao destinatário
}

type Servidor struct {
	Host   string
	Porta  int
	Raizes *x509.CertPool // confia no certificado do servidor (use em mail.Config.Raizes)

	opt  Opcoes
	ln   net.Listener
	cert tls.Certificate
	mu   sync.Mutex
	msgs []Recebida
	cons int
}

// Novo sobe o servidor em 127.0.0.1, numa porta livre. Feche com Fechar.
func Novo(o Opcoes) (*Servidor, error) {
	cert, raizes, err := certificado()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	if o.TLSImplicito {
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}})
	}
	s := &Servidor{Host: "127.0.0.1", Porta: ln.Addr().(*net.TCPAddr).Port, Raizes: raizes, opt: o, ln: ln, cert: cert}
	go s.aceitar() //jobs:ok servidor SMTP falso só dos testes; um pânico aqui é defeito do teste e deve aparecer
	return s, nil
}

func (s *Servidor) Fechar() { s.ln.Close() }

// Mensagens devolve o que o servidor recebeu.
func (s *Servidor) Mensagens() []Recebida {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Recebida(nil), s.msgs...)
}

// Conexoes conta as conexões abertas (para provar que não houve tentativa).
func (s *Servidor) Conexoes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cons
}

func (s *Servidor) aceitar() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.cons++
		s.mu.Unlock()
		go s.atender(c) //jobs:ok servidor SMTP falso só dos testes (veja acima)
	}
}

func certificado() (tls.Certificate, *x509.CertPool, error) {
	//token:ok chave e certificado de teste (criptografia, não é token)
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	modelo := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"localhost"},
		BasicConstraintsValid: true, IsCA: true,
	}
	//token:ok certificado de teste (criptografia, não é token)
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, &chave.PublicKey, chave)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	folha, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(folha)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: chave, Leaf: folha}, pool, nil
}

func (s *Servidor) atender(c net.Conn) {
	defer func() { c.Close() }()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	if s.opt.Atraso > 0 {
		time.Sleep(s.opt.Atraso)
	}
	_, viaTLS := c.(*tls.Conn)
	r := bufio.NewReader(c)
	resp := func(f string, a ...any) { fmt.Fprintf(c, f+"\r\n", a...) }
	resp("220 servidor-falso pronto")
	var m Recebida
	m.ViaTLS = viaTLS
	for {
		linha, err := r.ReadString('\n')
		if err != nil {
			return
		}
		linha = strings.TrimRight(linha, "\r\n")
		cmd := strings.ToUpper(linha)
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			fmt.Fprint(c, "250-servidor-falso\r\n")
			if s.opt.STARTTLS && !viaTLS {
				fmt.Fprint(c, "250-STARTTLS\r\n")
			}
			if s.opt.ExigeAuth != "" && (viaTLS || !s.opt.STARTTLS && !s.opt.TLSImplicito) {
				fmt.Fprint(c, "250-AUTH PLAIN\r\n")
			}
			resp("250 OK")
		case cmd == "STARTTLS":
			resp("220 pronto para TLS")
			t := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if err := t.Handshake(); err != nil {
				return
			}
			c, r, viaTLS = t, bufio.NewReader(t), true
			m.ViaTLS = true
			_ = c.SetDeadline(time.Now().Add(30 * time.Second))
		case strings.HasPrefix(cmd, "AUTH PLAIN"):
			partes := strings.Fields(linha)
			if len(partes) < 3 {
				resp("501 sem credencial")
				continue
			}
			bruto, _ := base64.StdEncoding.DecodeString(partes[2])
			cred := strings.Split(string(bruto), "\x00") // identidade \0 usuário \0 senha
			if len(cred) != 3 || cred[1]+":"+cred[2] != s.opt.ExigeAuth {
				resp("535 usuario ou senha invalidos")
				continue
			}
			m.Usuario, m.Senha = cred[1], cred[2]
			resp("235 autenticado")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			if s.opt.ExigeAuth != "" && m.Usuario == "" {
				resp("530 autenticacao necessaria")
				continue
			}
			m.De = strings.Trim(strings.TrimSpace(linha[len("MAIL FROM:"):]), "<>")
			resp("250 OK")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			if s.opt.RecusaRcpt {
				resp("550 destinatario recusado")
				continue
			}
			m.Para = strings.Trim(strings.TrimSpace(linha[len("RCPT TO:"):]), "<>")
			resp("250 OK")
		case cmd == "DATA":
			resp("354 envie")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			m.Dados = b.String()
			s.mu.Lock()
			s.msgs = append(s.msgs, m)
			s.mu.Unlock()
			resp("250 aceito")
			m = Recebida{ViaTLS: viaTLS}
		case cmd == "QUIT":
			resp("221 tchau")
			return
		case cmd == "RSET", cmd == "NOOP":
			resp("250 OK")
		default:
			resp("502 comando desconhecido")
		}
	}
}
