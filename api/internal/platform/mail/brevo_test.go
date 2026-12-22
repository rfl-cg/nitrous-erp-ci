package mail

import (
	"context"
	"fmt"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail/mailtest"
)

func TestBrevoSMTP(t *testing.T) {
	srv, err := mailtest.Novo(mailtest.Opcoes{STARTTLS: true, ExigeAuth: "login:chave-smtp"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Fechar)
	s := SMTP{
		Addr: fmt.Sprintf("%s:%d", srv.Host, srv.Porta), De: "Nitrous ERP <envio@nitrous.test>",
		Usuario: "login", Senha: "chave-smtp", ReplyTo: "resposta@nitrous.test", DominioMensagem: "mensagens.nitrous.test",
		Raizes: srv.Raizes, Descadastro: func(string) string { return "https://api.nitrous.test/descadastro" },
	}
	for i, replyTo := range []string{"loja@nitrous.test", ""} {
		if err := s.Enviar(context.Background(), Msg{Para: "ana@nitrous.test", Assunto: "Aviso", HTML: "<p>Olá &amp; bom dia</p>", Aviso: i == 0, ReplyTo: replyTo}); err != nil {
			t.Fatal(err)
		}
	}
	for i, recebido := range srv.Mensagens() {
		if !recebido.ViaTLS || recebido.Usuario != "login" || recebido.Senha != "chave-smtp" || recebido.De != "envio@nitrous.test" {
			t.Fatalf("transporte ou remetente incorreto: %+v", recebido)
		}
		m, err := netmail.ReadMessage(strings.NewReader(recebido.Dados))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(m.Header.Get("Message-ID"), "@mensagens.nitrous.test>") ||
			m.Header.Get("Reply-To") != []string{"loja@nitrous.test", "resposta@nitrous.test"}[i] || !strings.Contains(m.Header.Get("From"), "Nitrous ERP") {
			t.Fatalf("cabeçalhos do remetente: %v", m.Header)
		}
		link, post := m.Header.Get("List-Unsubscribe"), m.Header.Get("List-Unsubscribe-Post")
		if i == 0 && (link != "<https://api.nitrous.test/descadastro>" || post != "List-Unsubscribe=One-Click") ||
			i == 1 && (link != "" || post != "") {
			t.Fatalf("cabeçalhos de descadastro: %q e %q", link, post)
		}
		comRodape := strings.Contains(recebido.Dados, "Cancelar recebimento de avisos: https://api.nitrous.test/descadastro") &&
			strings.Contains(recebido.Dados, `href="https://api.nitrous.test/descadastro">Cancelar recebimento de avisos</a>`)
		if comRodape != (i == 0) {
			t.Fatal("rodapé de descadastro incorreto")
		}
		tipo, parametros, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
		if err != nil || tipo != "multipart/alternative" {
			t.Fatalf("tipo MIME: %q (%v)", tipo, err)
		}
		partes := multipart.NewReader(m.Body, parametros["boundary"])
		for _, esperado := range []string{"text/plain", "text/html"} {
			p, err := partes.NextPart()
			if err != nil || !strings.HasPrefix(p.Header.Get("Content-Type"), esperado) {
				t.Fatalf("parte %s: %v (%v)", esperado, p, err)
			}
		}
		if !strings.Contains(recebido.Dados, "Olá & bom dia") {
			t.Fatal("faltou o texto gerado a partir do HTML")
		}
	}
}

func TestBrevoSMTPRecusaServidorSemSTARTTLS(t *testing.T) {
	srv, err := mailtest.Novo(mailtest.Opcoes{ExigeAuth: "login:chave"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Fechar)
	s := SMTP{Addr: fmt.Sprintf("%s:%d", srv.Host, srv.Porta), De: "envio@nitrous.test", Usuario: "login", Senha: "chave"}
	err = s.Enviar(context.Background(), Msg{Para: "ana@nitrous.test"})
	if err == nil || !strings.Contains(err.Error(), "não oferece STARTTLS") || len(srv.Mensagens()) != 0 {
		t.Fatalf("esperava recusa sem STARTTLS, erro = %v", err)
	}
}
