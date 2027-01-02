package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	netmail "net/mail"
	"net/netip"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/idna"

	"nitrous/api/internal/platform/rede"
)

// Segurança da conexão com o servidor próprio da empresa.
const (
	SegTLS         = "tls"         // TLS desde o início (porta 465)
	SegSTARTTLS    = "starttls"    // começa em texto e exige a troca para TLS (porta 587)
	segOportunista = "oportunista" // SMTP da plataforma sem credenciais, como Mailpit.
	SegNenhuma     = "nenhuma"     // sem criptografia; só fora de produção (Mailpit, testes)
)

// PortasProducao são as únicas portas de SMTP aceitas em produção.
var PortasProducao = []int{25, 465, 587, 2525}

// TimeoutPadrao vale para a conexão inteira (conectar, conversar e enviar).
const TimeoutPadrao = 15 * time.Second

// Config é o servidor SMTP próprio de uma empresa, já com a senha aberta. Nunca vai para log, API ou MCP.
type Config struct {
	Host      string
	Porta     int
	Seguranca string
	Usuario   string
	Senha     string
	De        string // e-mail do remetente
	Nome      string // nome que aparece ao lado do remetente
	Timeout   time.Duration

	// Producao liga as proteções contra SSRF (sem loopback, rede privada ou link-local; só PortasProducao; exige TLS).
	Producao bool
	// Raizes substitui as autoridades de confiança no TLS (testes com certificado próprio). Nil usa as do sistema.
	Raizes *x509.CertPool
}

// ErrDestinoInterno diz que o servidor aponta para a rede interna.
var ErrDestinoInterno = errors.New("o servidor de e-mail aponta para um endereço interno e não é permitido")

func (c Config) remetente() netmail.Address { return netmail.Address{Name: c.Nome, Address: c.De} }

// dominioMensagem é o domínio do remetente para o Message-ID. Domínio com acento (aceito na configuração) vai em
// punycode; o que nem assim for um nome de host válido cai na conferência de cabecalho.
func (c Config) dominioMensagem() string {
	d := dominioDe(c.De)
	if a, err := idna.Punycode.ToASCII(d); err == nil {
		return a
	}
	return d
}

// ValidarPorta confere a porta e a segurança escolhidas.
func (c Config) ValidarPorta() error {
	if c.Porta < 1 || c.Porta > 65535 {
		return errors.New("a porta precisa estar entre 1 e 65535")
	}
	switch c.Seguranca {
	case SegTLS, SegSTARTTLS:
	case SegNenhuma:
		if c.Producao {
			return errors.New("o servidor precisa usar TLS ou STARTTLS")
		}
	default:
		return errors.New("a segurança precisa ser tls, starttls ou nenhuma")
	}
	if c.Producao {
		ok := false
		for _, p := range PortasProducao {
			ok = ok || p == c.Porta
		}
		if !ok {
			return fmt.Errorf("a porta %d não é permitida; use 25, 465, 587 ou 2525", c.Porta)
		}
	}
	return nil
}

// enderecoProibido usa o filtro compartilhado com os webhooks (platform/rede).
func enderecoProibido(ip netip.Addr) bool { return rede.EnderecoProibido(ip) }

// Resolver confere o host (com DNS). Em produção, qualquer endereço interno recusa.
func (c Config) Resolver(ctx context.Context) error {
	host := strings.TrimSpace(c.Host)
	if host == "" {
		return errors.New("informe o servidor")
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		if strings.ContainsAny(host, " /\\@:") {
			return errors.New("informe apenas o nome do host do servidor, sem http://, porta ou usuário")
		}
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		res, err := net.DefaultResolver.LookupNetIP(rctx, "ip", host)
		if err != nil || len(res) == 0 {
			return errors.New("não foi possível encontrar o servidor; confira o endereço")
		}
		ips = res
	}
	if c.Producao {
		for _, ip := range ips {
			if enderecoProibido(ip) {
				return ErrDestinoInterno
			}
		}
	}
	return nil
}

// Validar confere porta, segurança e host (com DNS) sem abrir conexão.
func (c Config) Validar(ctx context.Context) error {
	if err := c.ValidarPorta(); err != nil {
		return err
	}
	return c.Resolver(ctx)
}

func (c Config) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return TimeoutPadrao
}

// conectar abre a conexão. Em produção o endereço é conferido de novo no momento exato da conexão (Control),
// então uma resposta de DNS trocada depois da validação (rebinding) não leva à rede interna.
func (c Config) conectar(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: c.timeout()}
	if c.Producao {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			h, _, err := net.SplitHostPort(address)
			if err != nil {
				return ErrDestinoInterno
			}
			a, err := netip.ParseAddr(h)
			if err != nil || enderecoProibido(a) {
				return ErrDestinoInterno
			}
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	return d.DialContext(ctx, "tcp", net.JoinHostPort(strings.TrimSpace(c.Host), strconv.Itoa(c.Porta)))
}

func (c Config) tlsConfig() *tls.Config {
	return &tls.Config{ServerName: strings.TrimSpace(c.Host), MinVersion: tls.VersionTLS12, RootCAs: c.Raizes}
}

// EnviarPelaConfig envia pelo servidor próprio. Todo erro volta com texto claro, sem a senha e sem detalhes da rede.
func EnviarPelaConfig(ctx context.Context, c Config, m Msg) error {
	if Invalido(m.Para) {
		slog.DebugContext(ctx, "e-mail para domínio .invalid não enviado")
		return nil
	}
	if strings.ContainsAny(c.De+c.Nome, "\r\n") {
		return errors.New("endereço inválido na mensagem")
	}
	// destinatário e Reply-To conferidos antes de conectar, com as mesmas regras do SMTP da plataforma
	cab, para, err := cabecalho(c.remetente(), m.Para, m.ReplyTo, m.Assunto, c.dominioMensagem())
	if err != nil {
		return err
	}
	if err := c.Validar(ctx); err != nil {
		return err
	}
	m.Para = para.Address
	return enviarSMTP(ctx, c, m, cab, " da empresa")
}

func enviarSMTP(ctx context.Context, c Config, m Msg, cab []string, servidor string) error {
	conn, err := c.conectar(ctx)
	if err != nil {
		return erroSMTP(servidor, "conectar", err)
	}
	defer conn.Close()
	prazo := time.Now().Add(c.timeout())
	if limite, ok := ctx.Deadline(); ok && limite.Before(prazo) {
		prazo = limite
	}
	_ = conn.SetDeadline(prazo)
	conexao := conn
	parar := context.AfterFunc(ctx, func() { _ = conexao.SetDeadline(time.Now()) })
	defer parar()
	if c.Seguranca == SegTLS {
		conn = tls.Client(conn, c.tlsConfig())
	}
	cl, err := smtp.NewClient(conn, strings.TrimSpace(c.Host))
	if err != nil {
		return erroSMTP(servidor, "cumprimentar o servidor", err)
	}
	defer cl.Close()
	if c.Seguranca == SegSTARTTLS || c.Seguranca == segOportunista {
		startTLS, _ := cl.Extension("STARTTLS")
		if !startTLS && c.Seguranca == SegSTARTTLS {
			return errors.New("o servidor não oferece STARTTLS; escolha outra segurança")
		}
		if startTLS {
			if err := cl.StartTLS(c.tlsConfig()); err != nil {
				return erroSMTP(servidor, "ativar a criptografia", err)
			}
		}
	}
	if c.Usuario != "" {
		if c.Seguranca == SegNenhuma {
			// usuário e senha não viajam sem criptografia, nem fora de produção
			return errors.New("para usar usuário e senha, escolha TLS ou STARTTLS")
		}
		if err := cl.Auth(smtp.PlainAuth("", c.Usuario, c.Senha, strings.TrimSpace(c.Host))); err != nil {
			return erroSMTP(servidor, "entrar com o usuário e a senha", err)
		}
	}
	if err := cl.Mail(c.De); err != nil {
		return erroSMTP(servidor, "informar o remetente", err)
	}
	for _, destino := range append([]string{extrair(m.Para)}, m.Cc...) {
		if err := cl.Rcpt(destino); err != nil {
			return erroSMTP(servidor, "informar o destinatário", err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return erroSMTP(servidor, "enviar a mensagem", err)
	}
	if _, err := w.Write([]byte(montar(cab, m))); err != nil {
		return incerto(erroSMTP(servidor, "enviar a mensagem", err), err)
	}
	if err := w.Close(); err != nil {
		return incerto(erroSMTP(servidor, "enviar a mensagem", err), err)
	}
	_ = cl.Quit()
	return nil
}

// ErrEnvioIncerto marca a falha depois de o conteúdo começar a ser entregue, sem resposta do servidor: a mensagem pode ter saído.
var ErrEnvioIncerto = errors.New("envio incerto")

type erroIncerto struct{ error }

func (erroIncerto) Is(alvo error) bool { return alvo == ErrEnvioIncerto }

// incerto mantém a frase do erro; quando o servidor respondeu recusando (código SMTP), a mensagem com certeza não saiu.
func incerto(frase, causa error) error {
	var recusa *textproto.Error
	if errors.As(causa, &recusa) {
		return frase
	}
	return erroIncerto{frase}
}

// erroSMTP traduz a falha numa frase para o usuário. Mostra o código da resposta do servidor (550, 535…), nunca a senha.
func erroSMTP(servidor, etapa string, err error) error {
	var ne net.Error
	var te *textproto.Error
	switch {
	case errors.Is(err, ErrDestinoInterno):
		return ErrDestinoInterno
	case errors.As(err, &ne) && ne.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("o servidor de e-mail%s não respondeu a tempo (ao %s)", servidor, etapa)
	case errors.As(err, &te):
		return fmt.Errorf("o servidor de e-mail%s recusou (ao %s, código %d)", servidor, etapa, te.Code)
	}
	return fmt.Errorf("não foi possível %s no servidor de e-mail%s", etapa, servidor)
}
