package mail_test

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	netmail "net/mail"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/getsentry/sentry-go"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mail/mailtest"
	"nitrous/api/internal/platform/observ/observtest"
)

func msg() mail.Msg {
	return mail.Msg{Para: "ana@nitrous.test", Assunto: "Orçamento 12", Corpo: "Olá!\nSegue o orçamento."}
}

func TestProprioEnviaPorSTARTTLSComSenha(t *testing.T) {
	srv, err := mailtest.Novo(mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:segredo-da-loja"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Fechar()
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegSTARTTLS, Usuario: "loja", Senha: "segredo-da-loja",
		De: "contato@loja.nitrous.test", Nome: "Loja do Zé", Raizes: srv.Raizes}
	if err := mail.EnviarPelaConfig(context.Background(), c, msg()); err != nil {
		t.Fatal(err)
	}
	ms := srv.Mensagens()
	if len(ms) != 1 || !ms[0].ViaTLS || ms[0].Usuario != "loja" || ms[0].De != "contato@loja.nitrous.test" || ms[0].Para != "ana@nitrous.test" {
		t.Fatalf("mensagem recebida: %+v", ms)
	}
	if !strings.Contains(ms[0].Dados, "From: ") || !strings.Contains(ms[0].Dados, "contato@loja.nitrous.test") || !strings.Contains(ms[0].Dados, "Segue o orçamento.") {
		t.Fatalf("conteúdo: %q", ms[0].Dados)
	}
}

func TestProprioEnviaPorTLSImplicito(t *testing.T) {
	srv, err := mailtest.Novo(mailtest.Opcoes{TLSImplicito: true, ExigeAuth: "a:b"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Fechar()
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegTLS, Usuario: "a", Senha: "b", De: "x@loja.nitrous.test", Raizes: srv.Raizes}
	if err := mail.EnviarPelaConfig(context.Background(), c, msg()); err != nil {
		t.Fatal(err)
	}
	if ms := srv.Mensagens(); len(ms) != 1 || !ms[0].ViaTLS {
		t.Fatalf("mensagem: %+v", ms)
	}
}

func TestProprioSemCertificadoConfiavelFalha(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{STARTTLS: true})
	defer srv.Fechar()
	// sem Raizes: o certificado do servidor falso não é de uma autoridade conhecida
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegSTARTTLS, De: "x@loja.nitrous.test"}
	if err := mail.EnviarPelaConfig(context.Background(), c, msg()); err == nil {
		t.Fatal("aceitou um certificado não confiável")
	}
	if len(srv.Mensagens()) != 0 {
		t.Fatal("enviou mesmo assim")
	}
}

func TestProprioNaoRebaixaSTARTTLS(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{}) // não oferece STARTTLS
	defer srv.Fechar()
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegSTARTTLS, Usuario: "a", Senha: "b", De: "x@loja.nitrous.test"}
	err := mail.EnviarPelaConfig(context.Background(), c, msg())
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("esperava recusa por falta de STARTTLS: %v", err)
	}
}

func TestProprioSenhaSoComCriptografia(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{ExigeAuth: "a:b"})
	defer srv.Fechar()
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegNenhuma, Usuario: "a", Senha: "b", De: "x@loja.nitrous.test"}
	if err := mail.EnviarPelaConfig(context.Background(), c, msg()); err == nil {
		t.Fatal("mandou usuário e senha sem criptografia")
	}
}

func TestProprioFalhaClaraSemVazarSenha(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:certa"})
	defer srv.Fechar()
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegSTARTTLS, Usuario: "loja", Senha: "senha-errada-123", De: "x@loja.nitrous.test", Raizes: srv.Raizes}
	err := mail.EnviarPelaConfig(context.Background(), c, msg())
	if err == nil {
		t.Fatal("senha errada foi aceita")
	}
	if !strings.Contains(err.Error(), "535") || strings.Contains(err.Error(), "senha-errada-123") || strings.Contains(err.Error(), srv.Host) {
		t.Fatalf("erro mal formado: %v", err)
	}

	srv2, _ := mailtest.Novo(mailtest.Opcoes{RecusaRcpt: true})
	defer srv2.Fechar()
	err = mail.EnviarPelaConfig(context.Background(), mail.Config{Host: srv2.Host, Porta: srv2.Porta, Seguranca: mail.SegNenhuma, De: "x@loja.nitrous.test"}, msg())
	if err == nil || !strings.Contains(err.Error(), "550") {
		t.Fatalf("esperava o código 550: %v", err)
	}

	// ninguém escutando: conexão recusada, sem o endereço no texto
	srv3, _ := mailtest.Novo(mailtest.Opcoes{})
	porta := srv3.Porta
	srv3.Fechar()
	err = mail.EnviarPelaConfig(context.Background(), mail.Config{Host: "127.0.0.1", Porta: porta, Seguranca: mail.SegNenhuma, De: "x@loja.nitrous.test"}, msg())
	if err == nil || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("erro de conexão: %v", err)
	}
}

func TestProprioTimeout(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{Atraso: 3 * time.Second})
	defer srv.Fechar()
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegNenhuma, De: "x@loja.nitrous.test", Timeout: 300 * time.Millisecond}
	ini := time.Now()
	err := mail.EnviarPelaConfig(context.Background(), c, msg())
	if err == nil || !strings.Contains(err.Error(), "a tempo") {
		t.Fatalf("esperava erro de tempo: %v", err)
	}
	if d := time.Since(ini); d > 2*time.Second {
		t.Fatalf("demorou %v", d)
	}
}

func TestProprioRecusaCabecalhoInjetado(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{})
	defer srv.Fechar()
	m := msg()
	m.Para = "ana@nitrous.test\r\nBcc: alguem@fora.test"
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegNenhuma, De: "x@loja.nitrous.test"}
	if err := mail.EnviarPelaConfig(context.Background(), c, m); err == nil || len(srv.Mensagens()) != 0 {
		t.Fatal("aceitou quebra de linha no destinatário")
	}
}

func TestProprioSSRFEmProducao(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{})
	defer srv.Fechar()
	hosts := []string{"127.0.0.1", "localhost", "10.0.0.5", "192.168.1.10", "172.16.0.1", "169.254.169.254", "0.0.0.0", "::1", "[::1]",
		"100.64.0.1", "::ffff:127.0.0.1", "fe80::1", "fd00::1", "224.0.0.1"}
	for _, h := range hosts {
		porta := 587
		c := mail.Config{Host: h, Porta: porta, Seguranca: mail.SegSTARTTLS, De: "x@loja.nitrous.test", Producao: true}
		err := mail.EnviarPelaConfig(context.Background(), c, msg())
		if err == nil {
			t.Errorf("host %q foi aceito em produção", h)
			continue
		}
		// "[::1]" tem formato de URL e é recusado pelo formato; os demais, por serem internos
		if h != "[::1]" && !errors.Is(err, mail.ErrDestinoInterno) {
			t.Errorf("host %q: erro inesperado %v", h, err)
		}
	}
	// o servidor falso está em 127.0.0.1: mesmo na porta dele, em produção nem a conexão é tentada
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegSTARTTLS, De: "x@loja.nitrous.test", Producao: true}
	_ = mail.EnviarPelaConfig(context.Background(), c, msg())
	if srv.Conexoes() != 0 {
		t.Fatal("conectou numa rede interna em produção")
	}
}

func TestProprioPortasESegurancaEmProducao(t *testing.T) {
	ok := mail.Config{Host: "smtp.exemplo.nitrous.test", Porta: 587, Seguranca: mail.SegSTARTTLS, Producao: true}
	if err := ok.ValidarPorta(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []int{22, 80, 3306, 5432, 6379, 8080, 0, 70000} {
		c := ok
		c.Porta = p
		if c.ValidarPorta() == nil {
			t.Errorf("porta %d aceita em produção", p)
		}
	}
	c := ok
	c.Seguranca = mail.SegNenhuma
	if c.ValidarPorta() == nil {
		t.Error("sem criptografia aceito em produção")
	}
	c.Producao = false
	c.Porta = 1025
	if err := c.ValidarPorta(); err != nil {
		t.Errorf("fora de produção, Mailpit (1025, sem TLS) deve valer: %v", err)
	}
}

func TestEnderecosProibidos(t *testing.T) {
	c := mail.Config{Producao: true}
	for _, ip := range []string{"8.8.8.8", "200.147.67.142", "2001:4860:4860::8888"} {
		c.Host = ip
		if err := c.Resolver(context.Background()); err != nil {
			t.Errorf("%s público foi recusado: %v", ip, err)
		}
	}
	for _, ip := range []string{"127.0.0.2", "10.1.2.3", "192.168.0.1", "172.31.255.255", "169.254.1.1", "100.127.0.1", "240.0.0.1", "255.255.255.255", "::", "::ffff:10.0.0.1"} {
		if _, err := netip.ParseAddr(ip); err != nil {
			t.Fatal(err)
		}
		c.Host = ip
		if !errors.Is(c.Resolver(context.Background()), mail.ErrDestinoInterno) {
			t.Errorf("%s interno foi aceito", ip)
		}
	}
	for _, h := range []string{"http://smtp.exemplo.test", "smtp.exemplo.test:25", "user@smtp.exemplo.test", "a b"} {
		c.Host = h
		if c.Resolver(context.Background()) == nil {
			t.Errorf("host malformado %q aceito", h)
		}
	}
}

// Faixas que não podem ser servidor de e-mail, inclusive o IPv4 interno escondido em IPv6 de transição (SSRF).
func TestEnderecosProibidosFaixasEIPv6DeTransicao(t *testing.T) {
	proibidos := []string{
		"64:ff9b::a00:1", "64:ff9b::7f00:1", "64:ff9b::c0a8:1", "64:ff9b::a9fe:a9fe", // NAT64 → 10.0.0.1, 127.0.0.1, 192.168.0.1, 169.254.169.254
		"2002:a00:1::", "2002:7f00:1::1", "2002:c0a8:1::", // 6to4 → 10.0.0.1, 127.0.0.1, 192.168.0.1
		"::a00:1", "::7f00:1", "::c0a8:1", // IPv4-compatível
		"fec0::1", "fec0:1:2::3", // site-local
		"198.18.0.1", "198.19.255.255",
		"192.0.0.1", "192.0.0.170",
		"192.0.2.10", "198.51.100.7", "203.0.113.200", // TEST-NETs
		"2001:db8::1", "2001:db8:ffff::2",
		"100::1", "100::ffff",
		"64:ff9b:1::1", "64:ff9b:1:ffff::1", // NAT64 de uso local (RFC 8215)
		"2001::1", "2001:0:4136:e378:8000:63bf:3fff:fdd2", // Teredo
	}
	for _, s := range proibidos {
		if !errors.Is(mail.Config{Producao: true, Host: s}.Resolver(context.Background()), mail.ErrDestinoInterno) {
			t.Errorf("%s deveria ser proibido", s)
		}
	}
	publicos := []string{"8.8.8.8", "200.147.67.142", "198.17.255.255", "198.20.0.1", "192.0.1.1", "203.0.114.1", "2001:4860:4860::8888", "64:ff9b::808:808", "2002:808:808::", "100:0:0:1::1"}
	for _, s := range publicos {
		if err := (mail.Config{Producao: true, Host: s}).Resolver(context.Background()); err != nil {
			t.Errorf("%s público foi proibido: %v", s, err)
		}
	}
}

type plataformaFalsa struct{ n int }

func (p *plataformaFalsa) Ativo() bool                            { return true }
func (p *plataformaFalsa) Enviar(context.Context, mail.Msg) error { p.n++; return nil }

func TestRoteador(t *testing.T) {
	pf := &plataformaFalsa{}
	srv, _ := mailtest.Novo(mailtest.Opcoes{})
	defer srv.Fechar()
	propria := &mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegNenhuma, De: "x@loja.nitrous.test"}
	var cfg *mail.Config
	var errRes error
	r := &mail.Roteador{Plataforma: pf, Resolver: func(context.Context) (*mail.Config, error) { return cfg, errRes }}
	ctx := context.Background()

	if err := r.Enviar(ctx, msg()); err != nil || pf.n != 1 {
		t.Fatalf("sem configuração deve sair pela plataforma: %v %d", err, pf.n)
	}
	cfg = propria
	if err := r.Enviar(ctx, msg()); err != nil || pf.n != 1 || len(srv.Mensagens()) != 1 {
		t.Fatalf("com configuração deve sair pelo servidor próprio: %v plataforma=%d próprio=%d", err, pf.n, len(srv.Mensagens()))
	}
	// o servidor próprio falha: erro claro, SEM cair na plataforma
	srv.Fechar()
	err := r.Enviar(ctx, msg())
	var ep *mail.ErroServidorProprio
	if !errors.As(err, &ep) || pf.n != 1 {
		t.Fatalf("falha do servidor próprio deve voltar como erro e não cair na plataforma: %v (plataforma=%d)", err, pf.n)
	}
	// não conseguir ler/abrir a configuração também não cai na plataforma
	cfg, errRes = nil, errors.New("falha de banco")
	if err := r.Enviar(ctx, msg()); err == nil || pf.n != 1 {
		t.Fatalf("erro na configuração deve falhar: %v", err)
	}
	if !mail.AtivoPara(ctx, r) {
		t.Fatal("a plataforma está ativa")
	}
}

// Para resolve a configuração uma vez; os envios seguintes não voltam ao resolvedor (não abrem outra transação).
func TestRoteadorParaResolveUmaVez(t *testing.T) {
	pf := &plataformaFalsa{}
	chamadas := 0
	r := &mail.Roteador{Plataforma: pf, Resolver: func(context.Context) (*mail.Config, error) { chamadas++; return nil, nil }}
	e, err := mail.Preparar(context.Background(), r)
	if err != nil || !e.Ativo() {
		t.Fatalf("preparar: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := e.Enviar(context.Background(), msg()); err != nil {
			t.Fatal(err)
		}
	}
	if chamadas != 1 || pf.n != 3 {
		t.Fatalf("resolvedor chamado %d vezes, plataforma recebeu %d", chamadas, pf.n)
	}
}

// TestProprioCabecalhoComoPlataforma (ROB-42): o SMTP próprio usa o cabeçalho da plataforma, com Message-ID no domínio do
// remetente, destinatário e Reply-To conferidos e codificados.
func TestProprioCabecalhoComoPlataforma(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{})
	defer srv.Fechar()
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegNenhuma, De: "contato@loja.nitrous.test", Nome: "Loja do Zé"}
	m := msg()
	m.Para = "Ana Conceição <ana@nitrous.test>"
	m.ReplyTo = "Atendimento <resposta@loja.nitrous.test>"
	if err := mail.EnviarPelaConfig(context.Background(), c, m); err != nil {
		t.Fatal(err)
	}
	c.De = "contato@açaí.nitrous.test" // domínio com acento: o Message-ID vai em punycode
	if err := mail.EnviarPelaConfig(context.Background(), c, msg()); err != nil {
		t.Fatal(err)
	}
	ms := srv.Mensagens()
	if len(ms) != 2 || ms[0].Para != "ana@nitrous.test" {
		t.Fatalf("mensagens: %+v", ms)
	}
	r, err := netmail.ReadMessage(strings.NewReader(ms[0].Dados))
	if err != nil {
		t.Fatal(err)
	}
	if id := r.Header.Get("Message-ID"); !regexp.MustCompile(`^<[0-9a-f-]{36}@loja\.nitrous\.test>$`).MatchString(id) {
		t.Fatalf("Message-ID: %q", id)
	}
	de, _ := r.Header.AddressList("From")
	para, _ := r.Header.AddressList("To")
	resp, _ := r.Header.AddressList("Reply-To")
	assunto, _ := new(mime.WordDecoder).DecodeHeader(r.Header.Get("Subject"))
	if len(de) != 1 || de[0].Name != "Loja do Zé" || len(para) != 1 || para[0].Name != "Ana Conceição" || para[0].Address != "ana@nitrous.test" ||
		len(resp) != 1 || resp[0].Address != "resposta@loja.nitrous.test" || assunto != "Orçamento 12" || r.Header.Get("MIME-Version") != "1.0" {
		t.Fatalf("cabeçalho: %v", r.Header)
	}
	if r.Header.Get("List-Unsubscribe") != "" {
		t.Fatal("o descadastro é só da plataforma")
	}
	r, _ = netmail.ReadMessage(strings.NewReader(ms[1].Dados))
	if id := r.Header.Get("Message-ID"); !regexp.MustCompile(`^<[0-9a-f-]{36}@xn--aa-4iaz\.nitrous\.test>$`).MatchString(id) {
		t.Fatalf("Message-ID com domínio acentuado: %q", id)
	}
}

// TestProprioRecusaDestinatarioAntesDeConectar (ROB-42): destinatário ou Reply-To inválido dá o erro da plataforma sem
// abrir conexão com o servidor da empresa.
func TestProprioRecusaDestinatarioAntesDeConectar(t *testing.T) {
	srv, _ := mailtest.Novo(mailtest.Opcoes{})
	defer srv.Fechar()
	c := mail.Config{Host: srv.Host, Porta: srv.Porta, Seguranca: mail.SegNenhuma, De: "x@loja.nitrous.test"}
	casos := []struct{ para, replyTo, erro string }{
		{"ana@nitrous.test\r\nBcc: alguem@fora.test", "", "destinatário do e-mail inválido"},
		{"ana.nitrous.test", "", "destinatário do e-mail inválido"},
		{"", "", "destinatário do e-mail inválido"},
		{"ana@nitrous.test", "resposta.nitrous.test", "Reply-To do e-mail inválido"},
		{"ana@nitrous.test", "resposta@nitrous.test\nBcc: alguem@fora.test", "Reply-To do e-mail inválido"},
	}
	for _, caso := range casos {
		m := msg()
		m.Para, m.ReplyTo = caso.para, caso.replyTo
		if err := mail.EnviarPelaConfig(context.Background(), c, m); err == nil || err.Error() != caso.erro {
			t.Errorf("%q/%q: %v (esperava %q)", caso.para, caso.replyTo, err, caso.erro)
		}
	}
	if n := srv.Conexoes(); n != 0 || len(srv.Mensagens()) != 0 {
		t.Fatalf("conectou %d vez(es) com destinatário inválido", n)
	}
}

// ROB-67: banco fora ao ler a configuração de e-mail da empresa é falha de infraestrutura (503 com Retry-After), não
// regra (409); a causa fica guardada e vai ao Sentry, e a frase do usuário não leva o texto do banco. Já a configuração
// guardada que não abre (ErrConfigIlegivel) é problema da empresa: continua o conflito de sempre, com a mesma frase.
func TestRoteadorParaFalhaDeLeitura(t *testing.T) {
	o, eventos := observtest.Abrir(t)
	ctx := o.Contexto(context.Background())
	pf := &plataformaFalsa{}
	var erroResolver error
	r := &mail.Roteador{Plataforma: pf, Resolver: func(context.Context) (*mail.Config, error) { return nil, erroResolver }}
	chamadas := map[string]func() error{
		"Para":     func() error { _, err := r.Para(ctx); return err },
		"Preparar": func() error { _, err := mail.Preparar(ctx, r); return err },
		"Enviar":   func() error { return r.Enviar(ctx, msg()) },
	}

	t.Run("infraestrutura vira 503", func(t *testing.T) {
		causa := errors.New("conexão com o banco recusada")
		erroResolver = causa
		for nome, chama := range chamadas {
			err := chama()
			e, ok := apperr.As(err)
			if !ok || e.Kind != apperr.KindUnavailable || e.Retry != 5*time.Second || !errors.Is(err, causa) || !apperr.EhInfra(err) {
				t.Fatalf("%s: esperava Indisponivel com a causa e Retry-After, veio %#v", nome, err)
			}
			if strings.Contains(e.Msg, "banco") || !strings.Contains(e.Msg, "configuração de e-mail da empresa") {
				t.Fatalf("%s: a frase do usuário está errada: %q", nome, e.Msg)
			}
			var m *huma.ErrorModel
			if resp := httpapi.Err(ctx, err); !errors.As(resp, &m) || m.Status != http.StatusServiceUnavailable {
				t.Fatalf("%s: esperava 503, veio %#v", nome, resp)
			}
		}
		ev := eventos.Eventos()
		if len(ev) != 3 || ev[0].Transaction != "mail.config" || ev[0].Level != sentry.LevelError {
			t.Fatalf("esperava 3 falhas mail.config no Sentry, vieram %d: %+v", len(ev), ev)
		}
	})

	t.Run("configuração ilegível continua 409", func(t *testing.T) {
		antes := len(eventos.Eventos())
		causa := errors.New("mensagem de autenticação falhou")
		erroResolver = fmt.Errorf("%w: %w", mail.ErrConfigIlegivel, causa)
		for nome, chama := range chamadas {
			err := chama()
			e, ok := apperr.As(err)
			if !ok || e.Kind != apperr.KindConflict || e.Msg != "não foi possível ler a configuração de e-mail da empresa" || e.Retry != 0 || !errors.Is(err, causa) || apperr.EhInfra(err) {
				t.Fatalf("%s: esperava o conflito de sempre com a causa guardada, veio %#v", nome, err)
			}
			if err.Error() != e.Msg {
				t.Fatalf("%s: o texto do erro mudou: %q", nome, err.Error())
			}
			var m *huma.ErrorModel
			if resp := httpapi.Err(context.Background(), err); !errors.As(resp, &m) || m.Status != http.StatusConflict {
				t.Fatalf("%s: esperava 409, veio %#v", nome, resp)
			}
		}
		if n := len(eventos.Eventos()); n != antes {
			t.Fatalf("problema de configuração não é falha de infraestrutura e não avisa o Sentry: %d novos eventos", n-antes)
		}
		// ROB-69: já o canal HTTP registra a causa do 409 (aviso, não falha), uma vez por resposta, e a resposta é a mesma
		var m *huma.ErrorModel
		if resp := httpapi.Err(ctx, chamadas["Para"]()); !errors.As(resp, &m) || m.Status != http.StatusConflict || m.Detail != "não foi possível ler a configuração de e-mail da empresa" {
			t.Fatalf("esperava o mesmo 409, veio %#v", resp)
		}
		if ev := eventos.Eventos(); len(ev) != antes+1 || ev[antes].Transaction != "http.conflito_com_causa" || ev[antes].Level != sentry.LevelWarning {
			t.Fatalf("esperava um aviso http.conflito_com_causa, vieram %+v", ev[antes:])
		}
	})

	if pf.n != 0 {
		t.Fatalf("a falha de leitura não pode cair na plataforma: %d envios", pf.n)
	}
}
