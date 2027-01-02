package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mail/mailtest"
)

const webhookBrevo = "/v1/publico/email/brevo-webhook"

func TestBrevoWebhookDesativado(t *testing.T) {
	h := setup(t)
	expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, "inválido", nil), http.StatusNotFound)
}

func TestIsolamentoBrevoSupressoes(t *testing.T) {
	srv := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(c *config.Config) {
		c.Env = "dev"
		c.SMTPAddr = fmt.Sprintf("%s:%d", srv.Host, srv.Porta)
		c.SMTPFrom = "envio@nitrous.test"
		c.PublicURL = "https://api.nitrous.test"
		c.SMTPBrevoWebhookSecret = "segredo-webhook-de-teste"
	})
	// A captura SMTP deste cenário mede apenas os envios exercitados pelo teste.
	h.app.IAM.ConfigurarConfirmacao(nil, "")
	sufixo := uuid.NewString() + "@nitrous.test"
	email := "admin-brevo-" + sufixo
	expect(t, h.anon().do(http.MethodPost, "/v1/auth/cadastro?modo=token", map[string]any{
		"empresa": "Supressão Brevo", "nome": "Admin Brevo", "email": email, "senha": "senha-forte-123",
	}), http.StatusOK)
	ctx := context.Background()
	webhook := func(evento, email, token string, status int) {
		t.Helper()
		body := fmt.Sprintf(`{"event":%q,"email":%q,"id":123,"message-id":"<abc@nitrous.test>","ts_event":1700000000,"source":"SMTP"}`, evento, email)
		expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, body, map[string]string{"Authorization": "Bearer " + token}), status)
	}
	confere := func(email, motivo string) {
		t.Helper()
		hash := sha256.Sum256([]byte(strings.ToLower(email)))
		var gravado string
		err := h.db.Sys.QueryRow(ctx, `SELECT motivo FROM email_supressoes WHERE destinatario_hash = $1`, hash[:]).Scan(&gravado)
		if err != nil || gravado != motivo {
			t.Fatalf("motivo = %q (%v), esperado %q", gravado, err, motivo)
		}
	}
	webhook("hard_bounce", email, "errado", 401)
	webhook("soft_bounce", email, "segredo-webhook-de-teste", 204)

	com := pedirLink(h, email)
	expect(t, com, 200)
	h.app.IAM.AguardarRecuperacao()
	if msgs := srv.Mensagens(); len(msgs) != 1 || strings.Contains(msgs[0].Dados, "List-Unsubscribe") {
		t.Fatalf("esperava um e-mail de redefinição sem descadastro, chegaram %d", len(msgs))
	}

	webhook("unsubscribed", email, "segredo-webhook-de-teste", 204)
	confere(email, "unsubscribed")
	aviso := mail.Msg{Para: email, Assunto: "Aviso", Aviso: true}
	if err := h.app.Mail.Enviar(ctx, aviso); !errors.Is(err, mail.ErrEnderecoSuprimido) {
		t.Fatalf("aviso após descadastro: %v", err)
	}

	empresa, _ := h.empresa("Documentos Brevo")
	base := carregarBase(t, empresa)
	cotacao := "/v1/cotacoes/" + novaCotacao(t, empresa, base, email) + "/enviar"
	expect(t, pedirLink(h, email), 200)
	h.app.IAM.AguardarRecuperacao()
	envio := empresa.do(http.MethodPost, cotacao, map[string]any{})
	expect(t, envio, 200)
	if msgs := srv.Mensagens(); len(msgs) != 3 || !strings.Contains(msgs[2].Dados, "/cotacao/") ||
		envio.M()["enviados"] != float64(1) {
		t.Fatalf("esperava redefinição de senha e documento após descadastro, chegaram %d mensagens no total: %s", len(msgs), envio.Body)
	}

	webhook("hard_bounce", strings.ToUpper(email), "segredo-webhook-de-teste", 204)
	webhook("hard_bounce", email, "segredo-webhook-de-teste", 204)
	confere(email, "hard_bounce")
	for evento, endereco := range map[string]string{"spam": "spam-" + sufixo, "unsubscribed": "optout-" + sufixo} {
		webhook(evento, endereco, "segredo-webhook-de-teste", 204)
		confere(endereco, evento)
	}

	auth := map[string]string{"Authorization": "Bearer segredo-webhook-de-teste"}
	bloqueado, invalido := "blocked-"+sufixo, "invalid-"+sufixo
	lote := fmt.Sprintf(`[{"event":"blocked","email":%q},{"event":"invalid_email","email":%q},{"event":"soft_bounce","email":%q}]`,
		bloqueado, invalido, "soft-"+sufixo)
	expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, lote, auth), 204)
	confere(bloqueado, "blocked")
	confere(invalido, "invalid_email")
	for _, destino := range []string{bloqueado, invalido} {
		if err := h.app.Mail.Enviar(ctx, mail.Msg{Para: destino}); !errors.Is(err, mail.ErrEnderecoSuprimido) {
			t.Fatalf("esperava supressão global, erro = %v", err)
		}
	}
	expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, "["+strings.Repeat(`{"event":"soft_bounce"},`, 500)+`{"event":"soft_bounce"}]`, auth), 422)
	expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, strings.Repeat(" ", 1<<20)+`{"event":"soft_bounce"}`, auth), 413)

	msg := mail.Msg{Para: email, Assunto: "Teste"}
	antes := srv.Conexoes()
	if err := h.app.Mail.Enviar(ctx, msg); !errors.Is(err, mail.ErrEnderecoSuprimido) {
		t.Fatalf("esperava supressão, erro = %v", err)
	}
	webhook("unsubscribed", email, "segredo-webhook-de-teste", 204)
	confere(email, "hard_bounce")
	envio = empresa.do(http.MethodPost, cotacao, map[string]any{})
	expect(t, envio, 200)
	if envio.M()["enviados"] != float64(0) || !strings.Contains(string(envio.Body), "o endereço não aceita e-mails da plataforma") ||
		strings.Contains(string(envio.Body), "hard_bounce") {
		t.Fatalf("resultado da cotação após hard bounce: %s", envio.Body)
	}
	suprimido := pedirLink(h, email)
	sem := pedirLink(h, "inexistente@nitrous.test")
	h.app.IAM.AguardarRecuperacao()
	if suprimido.Status != com.Status || sem.Status != com.Status || string(suprimido.Body) != string(com.Body) || string(sem.Body) != string(com.Body) {
		t.Fatal("a resposta da redefinição de senha revelou o estado do destinatário")
	}
	if srv.Conexoes() != antes {
		t.Fatal("o SMTP recebeu uma conexão para endereço suprimido ou inexistente")
	}

	var permitido bool
	err := h.db.App.QueryRow(ctx, `SELECT has_table_privilege(current_user, 'email_supressoes', 'SELECT, INSERT, UPDATE, DELETE')`).Scan(&permitido)
	if err != nil || permitido {
		t.Fatalf("papel da aplicação tem acesso às supressões globais: %v (%v)", permitido, err)
	}
	if _, err := h.db.App.Exec(ctx, `SELECT destinatario_hash FROM email_supressoes`); err == nil {
		t.Fatal("papel da aplicação obteve acesso por coluna")
	}

	destino := "avisos-" + sufixo
	msg = mail.Msg{Para: destino, Assunto: "Aviso", Aviso: true}
	if err := h.app.Mail.Enviar(ctx, msg); err != nil {
		t.Fatal(err)
	}
	msgs := srv.Mensagens()
	token := regexp.MustCompile(`/v1/publico/email/descadastro\?token=([A-Za-z0-9_-]{86})`).FindStringSubmatch(msgs[len(msgs)-1].Dados)
	if len(token) != 2 {
		t.Fatal("faltou o link de descadastro no aviso")
	}
	path := "/v1/publico/email/descadastro?token=" + token[1]
	c := h.anon()
	confirmacao := c.do(http.MethodGet, path, nil)
	expect(t, confirmacao, 200)
	if confirmacao.Header.Get("Content-Type") != "text/html; charset=utf-8" || confirmacao.Header.Get("Cache-Control") != "no-store" || confirmacao.Header.Get("Referrer-Policy") != "no-referrer" || confirmacao.Header.Get("Content-Disposition") != "" ||
		!strings.Contains(string(confirmacao.Body), `<form method="post" action="?token=`+token[1]+`">`) ||
		!strings.Contains(string(confirmacao.Body), `name="List-Unsubscribe" value="One-Click"`) {
		t.Fatalf("formulário de confirmação inválido: %s", confirmacao.Body)
	}
	if err := h.app.Mail.Enviar(ctx, msg); err != nil {
		t.Fatalf("GET descadastrou o endereço: %v", err)
	}
	expect(t, c.do(http.MethodGet, "/v1/publico/email/descadastro?token=forjado", nil), 404)
	for _, invalido := range []string{"token-forjado", token[1]} {
		corpo := "List-Unsubscribe=One-Click"
		status := 404
		if invalido == token[1] {
			corpo = "List-Unsubscribe=outro"
			status = 422
		}
		req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/v1/publico/email/descadastro?token="+invalido, strings.NewReader(corpo))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		expect(t, c.send(req), status)
	}
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+path, strings.NewReader("List-Unsubscribe=One-Click"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	expect(t, c.send(req), 204)
	var corpoMultipart bytes.Buffer
	form := multipart.NewWriter(&corpoMultipart)
	if err := form.WriteField("List-Unsubscribe", "One-Click"); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req, _ = http.NewRequest(http.MethodPost, h.srv.URL+path, &corpoMultipart)
	req.Header.Set("Content-Type", form.FormDataContentType())
	expect(t, c.send(req), 204)
	confere(destino, "unsubscribed")
	if err := h.app.Mail.Enviar(ctx, msg); !errors.Is(err, mail.ErrEnderecoSuprimido) {
		t.Fatalf("aviso após confirmação do descadastro: %v", err)
	}
}

func TestBrevoSupressaoNaRegua(t *testing.T) {
	srv := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(c *config.Config) {
		c.Env = "dev"
		c.SMTPAddr = fmt.Sprintf("%s:%d", srv.Host, srv.Porta)
		c.SMTPFrom = "envio@nitrous.test"
		c.SMTPBrevoWebhookSecret = "segredo-webhook-de-teste"
	})
	// A captura SMTP deste cenário mede apenas os envios exercitados pelo teste.
	h.app.IAM.ConfigurarConfirmacao(nil, "")
	x := novaCobranca(t, h, "Cobranca Brevo")
	preparaTempo(t, h)
	x.politica(t, "0", "0", 0, true, true, "")
	x.passos(t, passoT(1, "Vencimento da conta", "Sua conta venceu"))
	id := x.receberVencida(t, h, x.cliente, "50,00", -2)
	body := fmt.Sprintf(`{"event":"spam","email":%q}`, x.email)
	expect(t, requisicaoJSON(t, h, http.MethodPost, webhookBrevo, body, map[string]string{"Authorization": "Bearer segredo-webhook-de-teste"}), 204)
	if res := rodaTempo(t, h, time.Now()); res.Cobranca != 1 {
		t.Fatalf("passos publicados: %+v", res)
	}
	rodadas(t, h, 3)
	hist := historico(t, x, id)
	if len(hist) != 1 || hist[0]["status"] != "ignorado" || hist[0]["motivo"] != mail.ErrEnderecoSuprimido.Error() {
		t.Fatalf("histórico do endereço suprimido: %v", hist)
	}
	if srv.Conexoes() != 0 {
		t.Fatal("o SMTP recebeu uma conexão para endereço suprimido")
	}
}
