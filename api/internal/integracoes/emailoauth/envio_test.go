package emailoauth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	netmail "net/mail"
	"strings"
	"testing"

	"nitrous/api/internal/platform/mail"
)

// CON-09: o envio pela API do Gmail e do Graph. Servidor falso de verdade (httptest); nada chama a rede.

func gmailFalso(t *testing.T, status int, resposta string) (*httptest.Server, *[]capturado) {
	t.Helper()
	var vistos []capturado
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		vistos = append(vistos, capturado{Path: r.URL.RequestURI(), Auth: r.Header.Get("Authorization"), Tipo: r.Header.Get("Content-Type"), Corpo: b})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resposta))
	}))
	t.Cleanup(s.Close)
	return s, &vistos
}

type capturado struct {
	Path, Auth, Tipo string
	Corpo            []byte
}

func TestGmailMIMEComAnexoELogo(t *testing.T) {
	s, vistos := gmailFalso(t, 200, `{"id":"1"}`)
	g := EnvioGmail{Token: "tok-secreto", De: "loja@nitrous.test", Nome: "Loja Ação", BaseURL: s.URL}
	xml := bytes.Repeat([]byte("<nfe>ç</nfe>"), 100)
	m := mail.ComLogomarca(mail.Msg{Para: "Cliente <cli@nitrous.test>", Assunto: "Nota fiscal nº 12 — ação", Corpo: "Segue a nota.\nhttps://nitrous.test/n/1",
		ReplyTo: "vendas@nitrous.test", Anexos: []mail.Anexo{{Nome: "nota ç.xml", Tipo: "application/xml", Dados: xml}}}, "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("\x89PNGfake")))
	if err := g.Enviar(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	v := (*vistos)[0]
	if v.Path != "/gmail/v1/users/me/messages/send" || v.Auth != "Bearer tok-secreto" || v.Tipo != "application/json" {
		t.Fatalf("chamada: %+v", v)
	}
	var in struct{ Raw string }
	_ = json.Unmarshal(v.Corpo, &in)
	if strings.ContainsAny(in.Raw, "+/=") {
		t.Fatalf("raw deveria ser base64url sem + / =: %.40s", in.Raw)
	}
	bruto, err := base64.RawURLEncoding.DecodeString(in.Raw)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(bruto))
	if err != nil {
		t.Fatalf("a mensagem não é um e-mail válido: %v", err)
	}
	if de := msg.Header.Get("From"); !strings.Contains(de, "loja@nitrous.test") {
		t.Fatalf("From deve ser a conta conectada: %s", de)
	}
	dec := new(mime.WordDecoder)
	if assunto, _ := dec.DecodeHeader(msg.Header.Get("Subject")); assunto != "Nota fiscal nº 12 — ação" {
		t.Fatalf("assunto: %q", assunto)
	}
	if !strings.Contains(msg.Header.Get("Reply-To"), "vendas@nitrous.test") || msg.Header.Get("Message-ID") == "" {
		t.Fatalf("cabeçalhos: %v", msg.Header)
	}
	tipo, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if tipo != "multipart/mixed" {
		t.Fatalf("com anexo deveria ser multipart/mixed: %s", tipo)
	}
	achou := false
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		if strings.Contains(p.Header.Get("Content-Disposition"), "attachment") {
			dados, _ := io.ReadAll(base64Reader(p))
			if !bytes.Equal(dados, xml) {
				t.Fatal("o anexo mudou no caminho")
			}
			nome, _ := dec.DecodeHeader(p.FileName())
			if nome != "nota ç.xml" {
				t.Fatalf("nome do anexo: %q", nome)
			}
			achou = true
		}
	}
	if !achou {
		t.Fatal("o anexo não está na mensagem")
	}
	if !bytes.Contains(bruto, []byte("Content-ID: <logomarca>")) {
		t.Fatal("a logomarca deveria ir embutida (cid)")
	}
}

func base64Reader(p *multipart.Part) io.Reader {
	b, _ := io.ReadAll(p)
	dec, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(b)), ""))
	return bytes.NewReader(dec)
}

func TestGmailMensagemGrandeUsaUploadERecusaAcimaDoLimite(t *testing.T) {
	s, vistos := gmailFalso(t, 200, `{"id":"1"}`)
	g := EnvioGmail{Token: "t", De: "loja@nitrous.test", BaseURL: s.URL}
	grande := bytes.Repeat([]byte{1, 2, 3, 4, 5, 6, 7, 8}, 700<<10) // ~5,6 MB: passa do envio simples
	if err := g.Enviar(context.Background(), mail.Msg{Para: "a@nitrous.test", Assunto: "x", Corpo: "x", Anexos: []mail.Anexo{{Nome: "a.bin", Dados: grande}}}); err != nil {
		t.Fatal(err)
	}
	if v := (*vistos)[0]; !strings.HasPrefix(v.Path, "/upload/gmail/v1/users/me/messages/send?uploadType=media") || v.Tipo != "message/rfc822" {
		t.Fatalf("deveria usar o envio por upload: %+v", v)
	}
	*vistos = nil
	enorme := bytes.Repeat([]byte{9}, 20<<20) // em base64 passa de 25 MB
	err := g.Enviar(context.Background(), mail.Msg{Para: "a@nitrous.test", Assunto: "x", Corpo: "x", Anexos: []mail.Anexo{{Nome: "a.bin", Dados: enorme}}})
	var pe *ErroProvedor
	if !errors.As(err, &pe) || !pe.Recusa || !strings.Contains(pe.Msg, "25 MB") || len(*vistos) != 0 {
		t.Fatalf("deveria recusar sem chamar o Gmail: %v %d", err, len(*vistos))
	}
}

func TestGmailErrosDoProvedor(t *testing.T) {
	casos := []struct {
		nome   string
		status int
		corpo  string
		quota  bool
		reaut  bool
		temp   bool
		trecho string
	}{
		{"limite diário", 403, `{"error":{"code":403,"message":"Daily user sending quota exceeded.","errors":[{"reason":"dailyLimitExceeded"}]}}`, true, false, false, "500 e-mails por dia"},
		{"limite por minuto", 429, `{"error":{"code":429,"message":"rate"}}`, true, false, false, "limite de envio"},
		{"token revogado", 401, `{"error":{"code":401,"message":"Invalid Credentials","status":"UNAUTHENTICATED"}}`, false, true, false, "Conecte a conta novamente"},
		{"sem escopo", 403, `{"error":{"code":403,"errors":[{"reason":"insufficientPermissions"}]}}`, false, true, false, "Conecte a conta novamente"},
		{"fora do ar", 503, `{}`, false, false, true, "indisponível"},
		{"recusada", 400, `{"error":{"code":400,"message":"Invalid To header","errors":[{"reason":"invalidArgument"}]}}`, false, false, false, "recusou"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			s, _ := gmailFalso(t, c.status, c.corpo)
			err := EnvioGmail{Token: "t", De: "loja@nitrous.test", BaseURL: s.URL}.Enviar(context.Background(), mail.Msg{Para: "a@nitrous.test", Assunto: "x", Corpo: "x"})
			var pe *ErroProvedor
			if !errors.As(err, &pe) {
				t.Fatalf("esperava ErroProvedor: %v", err)
			}
			if pe.Quota != c.quota || pe.Reautorizar != c.reaut || pe.Temporario != c.temp || !strings.Contains(pe.Msg, c.trecho) {
				t.Fatalf("%+v", pe)
			}
			if strings.Contains(pe.Msg, "Bearer") || strings.Contains(pe.Msg, "Credentials") {
				t.Fatalf("a mensagem não deve repetir o corpo do provedor: %s", pe.Msg)
			}
		})
	}
}

func TestGraphMontaFileAttachmentERecusaAnexoGrande(t *testing.T) {
	s, vistos := gmailFalso(t, 202, ``)
	g := EnvioGraph{Token: "tok", De: "loja@empresa.test", BaseURL: s.URL}
	dados := []byte("<nfe>ç</nfe>")
	m := mail.ComLogomarca(mail.Msg{Para: "Cliente <cli@nitrous.test>", Assunto: "Nota", Corpo: "Olá\nhttps://x.test/a", ReplyTo: "vendas@nitrous.test",
		Anexos: []mail.Anexo{{Nome: "nota.xml", Tipo: "application/xml", Dados: dados}}}, "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("\x89PNGfake")))
	if err := g.Enviar(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	v := (*vistos)[0]
	if v.Path != "/v1.0/me/sendMail" || v.Auth != "Bearer tok" {
		t.Fatalf("chamada: %+v", v)
	}
	var in struct {
		Message struct {
			Subject string
			Body    struct{ ContentType, Content string }
			To      []struct {
				EmailAddress struct{ Address string }
			} `json:"toRecipients"`
			ReplyTo     []struct{ EmailAddress struct{ Address string } } `json:"replyTo"`
			Attachments []struct {
				Tipo         string `json:"@odata.type"`
				Name         string
				ContentBytes string
				IsInline     bool
				ContentID    string `json:"contentId"`
			}
		}
		Salvar bool `json:"saveToSentItems"`
	}
	if err := json.Unmarshal(v.Corpo, &in); err != nil {
		t.Fatal(err)
	}
	if in.Message.Subject != "Nota" || in.Message.To[0].EmailAddress.Address != "cli@nitrous.test" || in.Message.ReplyTo[0].EmailAddress.Address != "vendas@nitrous.test" || !in.Salvar {
		t.Fatalf("mensagem: %+v", in)
	}
	if in.Message.Body.ContentType != "HTML" || !strings.Contains(in.Message.Body.Content, "cid:logomarca") {
		t.Fatalf("corpo: %+v", in.Message.Body)
	}
	if len(in.Message.Attachments) != 2 {
		t.Fatalf("anexos: %+v", in.Message.Attachments)
	}
	for _, a := range in.Message.Attachments {
		if a.Tipo != "#microsoft.graph.fileAttachment" {
			t.Fatalf("tipo: %s", a.Tipo)
		}
		if a.Name == "nota.xml" {
			if d, _ := base64.StdEncoding.DecodeString(a.ContentBytes); !bytes.Equal(d, dados) || a.IsInline {
				t.Fatalf("anexo comum: %+v", a)
			}
		} else if !a.IsInline || a.ContentID != "logomarca" {
			t.Fatalf("a logomarca deveria ser inline com contentId: %+v", a)
		}
	}
	// anexo acima de 3 MB: recusa clara, sem chamar o Graph (a sessão de upload exigiria um escopo de leitura)
	*vistos = nil
	err := g.Enviar(context.Background(), mail.Msg{Para: "a@nitrous.test", Assunto: "x", Corpo: "x", Anexos: []mail.Anexo{{Nome: "grande.pdf", Dados: make([]byte, 3<<20+1)}}})
	var pe *ErroProvedor
	if !errors.As(err, &pe) || !pe.Recusa || !strings.Contains(pe.Msg, "3 MB") || len(*vistos) != 0 {
		t.Fatalf("deveria recusar sem chamar o Graph: %v", err)
	}
}

func TestGraphQuotaERevogacao(t *testing.T) {
	s, _ := gmailFalso(t, 429, `{"error":{"code":"ErrorSendQuotaExceeded","message":"x"}}`)
	err := EnvioGraph{Token: "t", De: "loja@empresa.test", BaseURL: s.URL}.Enviar(context.Background(), mail.Msg{Para: "a@nitrous.test", Assunto: "x", Corpo: "x"})
	var pe *ErroProvedor
	if !errors.As(err, &pe) || !pe.Quota || !strings.Contains(pe.Msg, "Outlook") {
		t.Fatalf("quota: %v", err)
	}
	s2, _ := gmailFalso(t, 401, `{"error":{"code":"InvalidAuthenticationToken","message":"x"}}`)
	err = EnvioGraph{Token: "t", De: "loja@empresa.test", BaseURL: s2.URL}.Enviar(context.Background(), mail.Msg{Para: "a@nitrous.test", Assunto: "x", Corpo: "x"})
	if !errors.As(err, &pe) || !pe.Reautorizar {
		t.Fatalf("revogado: %v", err)
	}
}

func TestContaAPIRecusaEnderecoComQuebraDeLinha(t *testing.T) {
	s, vistos := gmailFalso(t, 200, `{}`)
	g := EnvioGmail{Token: "t", De: "loja@nitrous.test", BaseURL: s.URL}
	for _, m := range []mail.Msg{{Para: "a@nitrous.test\r\nBcc: x@y.test", Assunto: "x"}, {Para: "a@nitrous.test", ReplyTo: "x@y.test\nBcc: z@y.test", Assunto: "x"}} {
		if err := g.Enviar(context.Background(), m); err == nil {
			t.Fatalf("deveria recusar injeção de cabeçalho: %+v", m)
		}
	}
	if len(*vistos) != 0 {
		t.Fatal("nada deveria ter sido enviado")
	}
}
