package mail

import (
	"bufio"
	"context"
	"encoding/base64"
	"mime"
	"mime/multipart"
	"net"
	netmail "net/mail"
	"strings"
	"testing"
)

// servidorSMTP é um SMTP mínimo: aceita uma mensagem e devolve o conteúdo do DATA.
func servidorSMTP(t *testing.T) (addr string, recebido chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	recebido = make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		resp := func(l string) { c.Write([]byte(l + "\r\n")) }
		resp("220 fake ESMTP")
		var dados strings.Builder
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(l))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				resp("250 fake")
			case strings.HasPrefix(cmd, "MAIL"), strings.HasPrefix(cmd, "RCPT"):
				resp("250 ok")
			case cmd == "DATA":
				resp("354 envie")
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					dados.WriteString(l)
				}
				recebido <- dados.String()
				resp("250 aceito")
			case cmd == "QUIT":
				resp("221 tchau")
				return
			default:
				resp("250 ok")
			}
		}
	}()
	return ln.Addr().String(), recebido
}

func TestSMTPEnviaOsAnexosEmMultipart(t *testing.T) {
	addr, recebido := servidorSMTP(t)
	xml := []byte(`<?xml version="1.0"?><nfeProc><infNFe Id="NFe123"/></nfeProc>`)
	s := SMTP{Addr: addr, De: "Nitrous <nota@nitrous.test>"}
	err := s.Enviar(context.Background(), Msg{
		Para: "cliente@nitrous.test", Assunto: "Sua nota fiscal", Corpo: "Segue o link.\nObrigado.", ReplyTo: "loja@nitrous.test",
		Anexos: []Anexo{{Nome: "nfe-123.xml", Tipo: "application/xml", Dados: xml}},
	})
	if err != nil {
		t.Fatal(err)
	}
	msg := <-recebido
	if !strings.Contains(msg, "Content-Type: multipart/mixed; boundary=") {
		t.Fatalf("a mensagem com anexo deve ser multipart/mixed:\n%s", msg)
	}
	if !strings.Contains(msg, "Content-Type: application/xml; name=\"nfe-123.xml\"") || !strings.Contains(msg, "Content-Disposition: attachment") {
		t.Fatalf("anexo ausente:\n%s", msg)
	}
	semQuebras := strings.NewReplacer("\r", "", "\n", "").Replace(msg) // o base64 vai em linhas de 76 caracteres
	if !strings.Contains(semQuebras, base64.StdEncoding.EncodeToString(xml)) {
		t.Fatalf("o XML não veio em base64:\n%s", msg)
	}
	if !strings.Contains(msg, "Segue o link.") || !strings.Contains(msg, "Reply-To: loja@nitrous.test") {
		t.Fatalf("corpo ou cabeçalho perdidos:\n%s", msg)
	}
	if strings.Count(msg, "Content-Type: text/plain") != 1 {
		t.Fatalf("só a parte de texto deve ser text/plain:\n%s", msg)
	}
}

func TestSMTPSemAnexoContinuaTextoPuro(t *testing.T) {
	addr, recebido := servidorSMTP(t)
	s := SMTP{Addr: addr, De: "nota@nitrous.test"}
	if err := s.Enviar(context.Background(), Msg{Para: "a@nitrous.test", Assunto: "Oi", Corpo: "olá"}); err != nil {
		t.Fatal(err)
	}
	msg := <-recebido
	if strings.Contains(msg, "multipart") || !strings.Contains(msg, "Content-Type: text/plain; charset=utf-8") || !strings.Contains(msg, "olá") {
		t.Fatalf("mensagem simples: %s", msg)
	}
}

func TestSMTPConfirmaEmTextoEHTML(t *testing.T) {
	addr, recebido := servidorSMTP(t)
	s := SMTP{Addr: addr, De: "nota@nitrous.test"}
	err := s.Enviar(context.Background(), Msg{
		Para: "pessoa@nitrous.test", Assunto: "Confirme seu e-mail", Corpo: "Seu código: 123456", HTML: "<b>123456</b>",
	})
	if err != nil {
		t.Fatal(err)
	}
	msg := <-recebido
	for _, parte := range []string{"multipart/alternative", "text/plain", "Seu código: 123456", "text/html", "<b>123456</b>"} {
		if !strings.Contains(msg, parte) {
			t.Errorf("parte ausente: %q", parte)
		}
	}
}

// ROB-73: nome do anexo com aspas ou barra invertida não quebra os cabeçalhos,
// e o que já saía certo continua byte a byte igual.
func TestParametroNomeAnexo(t *testing.T) {
	antigo := func(nome string) string { return mime.QEncoding.Encode("utf-8", nome) }
	for _, nome := range []string{"nfe-123.xml", "Relatório de vendas.pdf", "Nota fiscal nº 1.xml", "a b c.txt", "ç.pdf", ""} {
		if got, want := parametroNome(nome), antigo(nome); got != want {
			t.Errorf("parametroNome(%q) = %q, queria o de antes %q", nome, got, want)
		}
	}
	// Com acento, o nome vira palavra codificada: nada de `"` ou `\` literais nela.
	longo := strings.Repeat(`Relatório "Vendas" \ abril `, 8) + ".pdf"
	for _, nome := range []string{`Relatório "Vendas" abril.pdf`, `ç\x.pdf`, longo} {
		if got := parametroNome(nome); strings.ContainsAny(got, `"\`) {
			t.Errorf("parametroNome(%q) = %q: sobrou aspa ou barra literal na palavra codificada", nome, got)
		}
	}
	dec := new(mime.WordDecoder)
	for _, nome := range []string{`Vendas "abril".xlsx`, `a\b.xml`, `Relatório "Vendas" abril.pdf`, `ç\x.pdf`, `x\"y\\z.pdf`, longo} {
		msg := montar([]string{"Subject: x", "MIME-Version: 1.0"}, Msg{Corpo: "oi", Anexos: []Anexo{{Nome: nome, Tipo: "application/xml", Dados: []byte("<a/>")}}})
		m, err := netmail.ReadMessage(strings.NewReader(msg))
		if err != nil {
			t.Fatal(err)
		}
		_, par, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
		if err != nil {
			t.Fatal(err)
		}
		pr := multipart.NewReader(m.Body, par["boundary"])
		var achou bool
		for {
			p, err := pr.NextPart()
			if err != nil {
				break
			}
			if !strings.HasPrefix(p.Header.Get("Content-Type"), "application/xml") {
				continue
			}
			achou = true
			_, ct, err := mime.ParseMediaType(p.Header.Get("Content-Type"))
			if err != nil {
				t.Fatalf("%q: Content-Type não lê: %v", nome, err)
			}
			_, cd, err := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
			if err != nil {
				t.Fatalf("%q: Content-Disposition não lê: %v", nome, err)
			}
			for _, lido := range []string{ct["name"], cd["filename"]} {
				if volta, err := dec.DecodeHeader(lido); err != nil || volta != nome {
					t.Errorf("%q voltou como %q (%v)", nome, volta, err)
				}
			}
		}
		if !achou {
			t.Errorf("%q: anexo não encontrado", nome)
		}
	}
}
