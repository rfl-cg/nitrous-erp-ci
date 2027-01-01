package mail

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	netmail "net/mail"
)

// fixarCabecalho fixa a data e o Message-ID do cabeçalho até o fim do teste.
func fixarCabecalho(t *testing.T) {
	t.Helper()
	a, n := agora, novoID
	t.Cleanup(func() { agora, novoID = a, n })
	quando := time.Date(2026, 12, 8, 14, 30, 5, 0, time.FixedZone("BRT", -3*3600))
	agora = func() time.Time { return quando }
	novoID = func() string { return "0f8a1c2e-3b4d-4e5f-8a9b-0c1d2e3f4a5b" }
}

func TestCabecalhoCampos(t *testing.T) {
	fixarCabecalho(t)
	de := netmail.Address{Name: "Loja do Zé", Address: "contato@loja.nitrous.test"}
	h, para, err := cabecalho(de, "Ana Conceição <ana@nitrous.test>", "Atendimento <resposta@loja.nitrous.test>", "Orçamento nº 12", "")
	if err != nil {
		t.Fatal(err)
	}
	esperado := []string{
		"From: =?utf-8?q?Loja_do_Z=C3=A9?= <contato@loja.nitrous.test>",
		"To: =?utf-8?q?Ana_Concei=C3=A7=C3=A3o?= <ana@nitrous.test>",
		"Subject: =?utf-8?q?Or=C3=A7amento_n=C2=BA_12?=",
		"Date: Tue, 08 Dec 2026 14:30:05 -0300",
		"Message-ID: <0f8a1c2e-3b4d-4e5f-8a9b-0c1d2e3f4a5b@loja.nitrous.test>",
		"MIME-Version: 1.0",
		`Reply-To: "Atendimento" <resposta@loja.nitrous.test>`,
	}
	if strings.Join(h, "\n") != strings.Join(esperado, "\n") {
		t.Fatalf("cabeçalho:\n%s\nesperado:\n%s", strings.Join(h, "\n"), strings.Join(esperado, "\n"))
	}
	if para.Address != "ana@nitrous.test" || para.Name != "Ana Conceição" {
		t.Fatalf("destinatário: %+v", para)
	}

	// Reply-To só com o e-mail sai sem nome; vazio não gera o campo; domínio explícito vence o do remetente.
	h, _, err = cabecalho(de, "ana@nitrous.test", "resposta@loja.nitrous.test", "Oi", "mensagens.nitrous.test")
	if err != nil || h[len(h)-1] != "Reply-To: resposta@loja.nitrous.test" || h[4] != "Message-ID: <0f8a1c2e-3b4d-4e5f-8a9b-0c1d2e3f4a5b@mensagens.nitrous.test>" {
		t.Fatalf("Reply-To ou domínio: %q (%v)", h, err)
	}
	h, _, err = cabecalho(de, "ana@nitrous.test", "", "Oi", "")
	if err != nil || len(h) != 6 || strings.HasPrefix(h[len(h)-1], "Reply-To") {
		t.Fatalf("sem Reply-To: %q (%v)", h, err)
	}
}

func TestCabecalhoMessageIDReal(t *testing.T) {
	h, _, err := cabecalho(netmail.Address{Address: "x@loja.nitrous.test"}, "ana@nitrous.test", "", "Oi", "")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^Message-ID: <[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}@loja\.nitrous\.test>$`).MatchString(h[4]) {
		t.Fatalf("Message-ID: %q", h[4])
	}
	if _, err := time.Parse(time.RFC1123Z, strings.TrimPrefix(h[3], "Date: ")); err != nil {
		t.Fatalf("Date: %q (%v)", h[3], err)
	}
}

func TestCabecalhoRecusa(t *testing.T) {
	de := netmail.Address{Address: "x@loja.nitrous.test"}
	casos := []struct{ para, replyTo, dominio, erro string }{
		{"ana@nitrous.test\r\nBcc: alguem@fora.test", "", "", "destinatário do e-mail inválido"},
		{"Ana <ana@nitrous.test>\nBcc: alguem@fora.test", "", "", "destinatário do e-mail inválido"},
		{"ana.nitrous.test", "", "", "destinatário do e-mail inválido"},
		{"", "", "", "destinatário do e-mail inválido"},
		{"ana@nitrous.test", "", "-loja.nitrous.test", "domínio do Message-ID inválido"},
		{"ana@nitrous.test", "", "loja nitrous.test", "domínio do Message-ID inválido"},
		{"ana@nitrous.test", "", "loja.nitrous.test>\r\nBcc: x", "domínio do Message-ID inválido"},
		{"ana@nitrous.test", "resposta.nitrous.test", "", "Reply-To do e-mail inválido"},
		{"ana@nitrous.test", "resposta@nitrous.test\r\nBcc: alguem@fora.test", "", "Reply-To do e-mail inválido"},
	}
	for _, c := range casos {
		h, para, err := cabecalho(de, c.para, c.replyTo, "Oi", c.dominio)
		if err == nil || err.Error() != c.erro || h != nil || para != nil {
			t.Errorf("%q/%q/%q: %v (esperava %q)", c.para, c.replyTo, c.dominio, err, c.erro)
		}
	}
}

// TestSMTPPlataformaCabecalhoIgual é o «golden» do e-mail da plataforma (regra 11): o cabeçalho sai byte a byte como
// antes do cabecalho compartilhado (ROB-42), inclusive o descadastro, que só a plataforma põe.
func TestSMTPPlataformaCabecalhoIgual(t *testing.T) {
	fixarCabecalho(t)
	casos := []struct {
		s        SMTP
		m        Msg
		esperado string
	}{
		{
			SMTP{De: "Nitrous ERP <envio@nitrous.test>", ReplyTo: "resposta@nitrous.test", DominioMensagem: "mensagens.nitrous.test",
				Descadastro: func(string) string { return "https://api.nitrous.test/descadastro" }},
			Msg{Para: "Ana Conceição <ana@nitrous.test>", Assunto: "Aviso de cobrança — março", Corpo: "Olá", Aviso: true},
			"From: \"Nitrous ERP\" <envio@nitrous.test>\r\n" +
				"To: =?utf-8?q?Ana_Concei=C3=A7=C3=A3o?= <ana@nitrous.test>\r\n" +
				"Subject: =?utf-8?q?Aviso_de_cobran=C3=A7a_=E2=80=94_mar=C3=A7o?=\r\n" +
				"Date: Tue, 08 Dec 2026 14:30:05 -0300\r\n" +
				"Message-ID: <0f8a1c2e-3b4d-4e5f-8a9b-0c1d2e3f4a5b@mensagens.nitrous.test>\r\n" +
				"MIME-Version: 1.0\r\n" +
				"Reply-To: resposta@nitrous.test\r\n" +
				"List-Unsubscribe: <https://api.nitrous.test/descadastro>\r\n" +
				"List-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n",
		},
		{
			SMTP{De: "nota@nitrous.test"},
			Msg{Para: "a@nitrous.test", Assunto: "Oi", Corpo: "olá", ReplyTo: "Loja do Zé <loja@nitrous.test>"},
			"From: <nota@nitrous.test>\r\n" +
				"To: <a@nitrous.test>\r\n" +
				"Subject: Oi\r\n" +
				"Date: Tue, 08 Dec 2026 14:30:05 -0300\r\n" +
				"Message-ID: <0f8a1c2e-3b4d-4e5f-8a9b-0c1d2e3f4a5b@nitrous.test>\r\n" +
				"MIME-Version: 1.0\r\n" +
				"Reply-To: =?utf-8?q?Loja_do_Z=C3=A9?= <loja@nitrous.test>\r\n",
		},
	}
	for _, c := range casos {
		addr, recebido := servidorSMTP(t)
		c.s.Addr = addr
		if err := c.s.Enviar(context.Background(), c.m); err != nil {
			t.Fatal(err)
		}
		msg := <-recebido
		cab := msg[:strings.Index(msg, "Content-Type: ")]
		if cab != c.esperado {
			t.Fatalf("cabeçalho da plataforma mudou:\n%q\nesperado:\n%q", cab, c.esperado)
		}
	}
}

func TestDominioDe(t *testing.T) {
	casos := map[string]string{
		"contato@empresa.test": "empresa.test",
		"sem-arroba":           "sem-arroba",
		"a@meio@empresa.test":  "empresa.test",
	}
	for endereco, want := range casos {
		if got := dominioDe(endereco); got != want {
			t.Errorf("dominioDe(%q) = %q, quer %q", endereco, got, want)
		}
	}
}

func TestAnexoSemQuebraDeLinhaNosCabecalhos(t *testing.T) {
	out := partesAnexos("lim", []Anexo{{Nome: "a.txt", Tipo: "text/plain\r\nBcc: x@y.test", ContentID: "cid\r\nX-Evil: 1", Dados: []byte("x")}})
	if strings.Contains(out, "\r\nBcc:") || strings.Contains(out, "\r\nX-Evil:") {
		t.Fatalf("injeção de cabeçalho no anexo:\n%s", out)
	}
}
