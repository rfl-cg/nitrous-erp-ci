// Package rede guarda a proteção contra SSRF compartilhada pelo SMTP próprio (CF-08) e pelos webhooks de saída (W-03):
// quais endereços nunca são um destino público e um cliente HTTP que só conecta ao endereço já validado.
package rede

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

// ErrEnderecoNaoEncontrado diz que o nome do destino não resolveu no DNS (ou resolveu para nada). A mensagem é a mesma de sempre;
// quem precisa saber a causa usa errors.Is, não o texto (ROB-54).
var ErrEnderecoNaoEncontrado = errors.New("não foi possível encontrar o endereço; confira o nome")

// ErrDestinoInterno diz que o destino aponta para a rede interna.
var ErrDestinoInterno = errors.New("o destino aponta para um endereço interno e não é permitido")

// faixasProibidas são as redes que nunca são um destino público: reservadas, de documentação, de teste e de
// transição. Loopback, privado, link-local e multicast saem dos métodos de netip.Addr.
var faixasProibidas = func() []netip.Prefix {
	var fs []netip.Prefix
	for _, c := range []string{
		"100.64.0.0/10",   // CGNAT
		"192.0.0.0/24",    // protocolo IETF
		"192.0.2.0/24",    // TEST-NET-1
		"198.18.0.0/15",   // teste de desempenho
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"fec0::/10",       // site-local (obsoleto)
		"2001:db8::/32",   // documentação
		"100::/64",        // descarte
		"64:ff9b:1::/48",  // NAT64 de uso local (RFC 8215)
		"2001::/32",       // Teredo
	} {
		fs = append(fs, netip.MustParsePrefix(c))
	}
	return fs
}()

var (
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	seisParaQ = netip.MustParsePrefix("2002::/16")
	v4Compat  = netip.MustParsePrefix("::/96")
	// metadados de nuvem: link-local (169.254.169.254 e vizinhos) e o endereço IPv6 da AWS.
	metadados = []netip.Prefix{netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("fd00:ec2::/32"), netip.MustParsePrefix("fe80::/10")}
)

// embutido devolve o IPv4 escondido num endereço de transição (NAT64, 6to4, IPv4-compatível), se houver.
func embutido(ip netip.Addr) (netip.Addr, bool) {
	if !ip.Is6() {
		return netip.Addr{}, false
	}
	b := ip.As16()
	switch {
	case nat64.Contains(ip), v4Compat.Contains(ip) && !ip.IsUnspecified() && ip != netip.IPv6Loopback():
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	case seisParaQ.Contains(ip):
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	}
	return netip.Addr{}, false
}

// EnderecoProibido: loopback, rede privada, link-local, CGNAT, não especificado, multicast, reservados e de
// documentação, e IPv4 proibido embrulhado em IPv6 de transição.
func EnderecoProibido(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if v4, ok := embutido(ip); ok {
		return EnderecoProibido(v4)
	}
	for _, f := range faixasProibidas {
		if f.Contains(ip) {
			return true
		}
	}
	if ip.Is4() {
		b := ip.As4()
		if b[0] == 0 || b[0] >= 240 { // "esta rede", reservado e broadcast
			return true
		}
	}
	return false
}

// Metadados diz se o endereço é de metadados de nuvem (link-local). Fica proibido até onde a rede local é permitida.
func Metadados(ip netip.Addr) bool {
	ip = ip.Unmap()
	if v4, ok := embutido(ip); ok {
		return Metadados(v4)
	}
	for _, f := range metadados {
		if f.Contains(ip) {
			return true
		}
	}
	return false
}

// Politica diz o que um destino pode ser. O padrão (zero) é o de produção: só endereço público.
type Politica struct {
	// PermitirLocal libera loopback e rede privada (desenvolvimento e testes). Metadados de nuvem e endereços
	// não roteáveis (0.0.0.0, multicast) continuam proibidos.
	PermitirLocal bool
}

// Proibido diz se a política recusa o endereço.
func (p Politica) Proibido(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsMulticast() || Metadados(ip) {
		return true
	}
	if p.PermitirLocal {
		return false
	}
	return EnderecoProibido(ip)
}

// Resolver devolve os endereços do host (já em IP, ou pelo DNS) e falha se algum deles for proibido pela política.
// Um nome que resolve para um endereço público e outro interno é recusado inteiro: não há como saber qual a conexão usará.
func (p Politica) Resolver(ctx context.Context, host string) ([]netip.Addr, error) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" {
		return nil, errors.New("informe o endereço")
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		ips = []netip.Addr{ip}
	} else {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		res, err := net.DefaultResolver.LookupNetIP(rctx, "ip", host)
		if err != nil || len(res) == 0 {
			return nil, ErrEnderecoNaoEncontrado
		}
		ips = res
	}
	for _, ip := range ips {
		if p.Proibido(ip) {
			return nil, ErrDestinoInterno
		}
	}
	return ips, nil
}

// Cliente devolve um cliente HTTP para chamar destinos de terceiros com segurança: não segue redirecionamentos,
// resolve o nome a cada conexão, recusa endereço proibido e conecta direto ao IP validado (um DNS que muda entre a
// conferência e a conexão não leva à rede interna). Sem proxy do ambiente.
func (p Politica) Cliente(limite time.Duration) *http.Client { return p.ClienteTLS(limite, nil) }

// ClienteTLS é o Cliente com uma configuração TLS própria (certificado de cliente para mTLS, raízes de confiança).
func (p Politica) ClienteTLS(limite time.Duration, tlsCfg *tls.Config) *http.Client {
	d := &net.Dialer{Timeout: limite, Control: func(_, address string, _ syscall.RawConn) error {
		h, _, err := net.SplitHostPort(address)
		if err != nil {
			return ErrDestinoInterno
		}
		a, err := netip.ParseAddr(h)
		if err != nil || p.Proibido(a) {
			return ErrDestinoInterno
		}
		return nil
	}}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, porta, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := p.Resolver(ctx, host)
			if err != nil {
				return nil, err
			}
			var ultimo error
			for _, ip := range ips {
				c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), porta))
				if err == nil {
					return c, nil
				}
				ultimo = err
			}
			return nil, ultimo
		},
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   limite,
		ResponseHeaderTimeout: limite,
		MaxIdleConns:          0,
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{
		Transport:     tr,
		Timeout:       limite,
		CheckRedirect: SemRedirecionar,
	}
}

// ClienteHostFixo é o cliente das APIs de endereço fixo (escrito no código, nunca vindo de usuário), que levam credencial: prazo total e
// sem seguir redirecionamento. Para destino informado por alguém, use Politica.Cliente (anti-SSRF).
func ClienteHostFixo(limite time.Duration) *http.Client {
	return &http.Client{Timeout: limite, CheckRedirect: SemRedirecionar}
}

// SemRedirecionar é o CheckRedirect de um cliente HTTP que não segue redirecionamento: a resposta 3xx volta como está para quem chamou,
// sem ir ao endereço novo (a chamada, com as credenciais, não é levada a outro destino). Uso: &http.Client{CheckRedirect: rede.SemRedirecionar}.
// A guarda scripts/check-go-externo.mjs reprova http.ErrUseLastResponse fora deste pacote.
func SemRedirecionar(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// SeguirSemCredenciais é o CheckRedirect do provedor que, de verdade, responde 3xx no uso normal e cuja chamada leva credencial (a Stone
// entrega o arquivo por um 307 para um endereço de armazenamento). Segue até 10 redirecionamentos, mas, quando o destino não é o mesmo
// esquema, host e porta da chamada original, tira da chamada seguinte Authorization, Cookie e os cabeçalhos extras dados (o net/http só
// compara o nome do host, sem a porta, e só tira Authorization e Cookie). A credencial nunca vai a outro endereço.
func SeguirSemCredenciais(extras ...string) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("redirecionamentos demais")
		}
		if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return errors.New("redirecionamento de https para http recusado")
		}
		if o := via[0].URL; o.Scheme != req.URL.Scheme || o.Host != req.URL.Host {
			for _, h := range append([]string{"Authorization", "Cookie"}, extras...) {
				req.Header.Del(h)
			}
		}
		return nil
	}
}

// LerLimitado lê até max bytes do corpo e descarta o resto (até descarte bytes), para a conexão poder ser fechada sem
// baixar uma resposta enorme.
func LerLimitado(r io.Reader, max, descarte int64) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, max))
	if err != nil {
		return string(b), fmt.Errorf("leitura da resposta: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(r, descarte))
	return string(b), nil
}

// ErrCorpoGrande diz que o corpo da resposta passou do teto que o chamador aceita.
var ErrCorpoGrande = errors.New("a resposta passou do tamanho máximo aceito")

// LerCorpo lê o corpo de uma resposta de serviço de fora, aceitando no máximo limite bytes. Corpo maior devolve ErrCorpoGrande
// (nunca o corpo cortado) sem guardar mais que limite+1 bytes na memória; falha de leitura volta embrulhada em «leitura da resposta».
// Leitura nova de resposta externa usa esta função ou LerJSON; a guarda scripts/check-go-externo.mjs reprova io.LimitReader(x.Body, n) sem o +1.
func LerCorpo(r io.Reader, limite int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limite+1))
	if err != nil {
		return nil, fmt.Errorf("leitura da resposta: %w", err)
	}
	if int64(len(b)) > limite {
		return nil, ErrCorpoGrande
	}
	return b, nil
}

// LerResposta lê o corpo de res com LerCorpo. Numa recusa (status >= 300) com corpo acima do teto, quem decide é o status: devolve
// corpo vazio sem erro, e quem chama traduz o status como sempre (401 reconecta, 429 espera, 5xx tenta de novo), só sem a mensagem
// do serviço. Na resposta de sucesso, corpo acima do teto é ErrCorpoGrande.
func LerResposta(res *http.Response, limite int64) ([]byte, error) {
	b, err := LerCorpo(res.Body, limite)
	if errors.Is(err, ErrCorpoGrande) && res.StatusCode >= 300 {
		return nil, nil
	}
	return b, err
}

// LerJSON decodifica o corpo de uma resposta de serviço de fora em dst, com o teto e os erros de LerCorpo.
func LerJSON(r io.Reader, limite int64, dst any) error {
	b, err := LerCorpo(r, limite)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}
