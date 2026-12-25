package app_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mail/mailtest"
)

// CF-08: o SMTP próprio da empresa. Nenhum e-mail sai de verdade: o servidor é falso (mailtest) e o da plataforma é
// a memória dos testes.

var cotacoesDeTeste atomic.Int64

const senhaSMTP = "senha-do-smtp-da-loja-9981"

func servidorFalso(t *testing.T, o mailtest.Opcoes) *mailtest.Servidor {
	t.Helper()
	s, err := mailtest.Novo(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fechar)
	return s
}

func formularioSMTP(s *mailtest.Servidor, extra map[string]any) map[string]any {
	f := map[string]any{"modo": "proprio", "host": s.Host, "porta": s.Porta, "seguranca": "starttls", "usuario": "loja", "senha": senhaSMTP,
		"remetente_email": "contato@loja.nitrous.test", "remetente_nome": "Loja do Zé"}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

// enviarCotacao dispara um e-mail "da empresa" (cotação a um fornecedor) e devolve a resposta do envio.
func enviarCotacao(t *testing.T, c *client, b base, destino string) resp {
	t.Helper()
	r := c.do("POST", "/v1/cotacoes/"+novaCotacao(t, c, b, destino)+"/enviar", map[string]any{})
	expect(t, r, 200)
	return r
}

// novaCotacao cria uma cotação com um fornecedor e devolve o id.
func novaCotacao(t *testing.T, c *client, b base, destino string) string {
	t.Helper()
	// nenhum é o do fornecedor de montarDevCompra (04221987000125), para os dois conviverem na mesma empresa
	docs := []string{"99999999000191", "11222333000181", "42407426000104", "22333444000181", "11444777000161"}
	n := int(cotacoesDeTeste.Add(1))
	forn := fornecedor(t, c, docs[n%len(docs)], "Espumil")
	r := c.do("POST", "/v1/produtos", produto(b, "Item "+destino, nil))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	r = c.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05", "prazo": "2026-11-12",
		"fornecedores": []map[string]any{{"fornecedor_id": forn, "email": destino}},
		"itens":        []map[string]any{{"item_id": item, "quantidade": "4"}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestEmailConfigPadraoEPlataforma(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Email Padrao")
	b := carregarBase(t, c)
	r := c.do("GET", "/v1/config/emails", nil)
	expect(t, r, 200)
	if m := r.M(); m["modo"] != "sistema" || m["tem_senha"] != false {
		t.Fatalf("padrão: %s", r.Body)
	}
	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	if env := enviarCotacao(t, c, b, "vendas@espumil.nitrous.test"); env.M()["enviados"].(float64) != 1 {
		t.Fatalf("envio: %s", env.Body)
	}
	if n := len(h.app.Mail.(*mail.Memoria).Todas()); n != antes+1 {
		t.Fatalf("sem configuração o e-mail deve sair pela plataforma (antes %d, agora %d)", antes, n)
	}
}

func TestEmailConfigEnviaPeloServidorProprio(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:" + senhaSMTP})
	h.app.EmailConfig.Raizes = srv.Raizes
	c, _ := h.empresa("Email Proprio")
	b := carregarBase(t, c)

	r := c.do("PUT", "/v1/config/emails", formularioSMTP(srv, nil))
	expect(t, r, 200)
	if m := r.M(); m["modo"] != "proprio" || m["tem_senha"] != true || m["host"] != srv.Host {
		t.Fatalf("salvar: %s", r.Body)
	}
	if strings.Contains(string(r.Body), senhaSMTP) {
		t.Fatal("a resposta de salvar devolveu a senha")
	}
	g := c.do("GET", "/v1/config/emails", nil)
	if strings.Contains(string(g.Body), senhaSMTP) || strings.Contains(string(g.Body), "senha\"") && !strings.Contains(string(g.Body), "tem_senha") {
		t.Fatalf("a leitura devolveu a senha: %s", g.Body)
	}
	for _, chave := range g.M() {
		if s, ok := chave.(string); ok && strings.Contains(s, senhaSMTP) {
			t.Fatal("a senha apareceu na leitura")
		}
	}

	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	if env := enviarCotacao(t, c, b, "vendas@espumil.nitrous.test"); env.M()["enviados"].(float64) != 1 {
		t.Fatalf("envio: %s", env.Body)
	}
	ms := srv.Mensagens()
	if len(ms) != 1 || !ms[0].ViaTLS || ms[0].Usuario != "loja" || ms[0].De != "contato@loja.nitrous.test" || ms[0].Para != "vendas@espumil.nitrous.test" {
		t.Fatalf("o servidor da empresa deveria receber 1 e-mail com TLS, autenticado e com o remetente dela: %+v", ms)
	}
	if !strings.Contains(ms[0].Dados, "=?utf-8?q?Loja_do_Z=C3=A9?= <contato@loja.nitrous.test>") || !strings.Contains(ms[0].Dados, "/cotacao/") {
		t.Fatalf("conteúdo do e-mail: %q", ms[0].Dados)
	}
	if n := len(h.app.Mail.(*mail.Memoria).Todas()); n != antes {
		t.Fatalf("com o servidor próprio ligado nada deve sair pela plataforma (antes %d, agora %d)", antes, n)
	}

	// a senha só existe cifrada no banco e fora da auditoria
	ctx := context.Background()
	var cifrada []byte
	if err := h.db.Sys.QueryRow(ctx, `SELECT senha_cifrada FROM email_config`).Scan(&cifrada); err != nil || len(cifrada) == 0 || strings.Contains(string(cifrada), senhaSMTP) {
		t.Fatalf("senha no banco: %v (%d bytes)", err, len(cifrada))
	}
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE dados::text LIKE '%' || $1 || '%'`, senhaSMTP).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a senha apareceu na auditoria (%d, %v)", n, err)
	}

	// voltar ao servidor do sistema: os dados ficam guardados, mas o e-mail sai pela plataforma de novo
	r = c.do("PUT", "/v1/config/emails", map[string]any{"modo": "sistema"})
	expect(t, r, 200)
	if m := r.M(); m["modo"] != "sistema" || m["host"] != srv.Host || m["tem_senha"] != true {
		t.Fatalf("modo sistema: %s", r.Body)
	}
	enviarCotacao(t, c, b, "outro@espumil.nitrous.test")
	if len(srv.Mensagens()) != 1 || len(h.app.Mail.(*mail.Memoria).Todas()) != antes+1 {
		t.Fatal("no modo sistema o e-mail deve sair pela plataforma")
	}
}

func TestEmailConfigSenhaMantidaSoParaOMesmoDestino(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:" + senhaSMTP})
	h.app.EmailConfig.Raizes = srv.Raizes
	c, _ := h.empresa("Email Senha Mantida")
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, nil)), 200)

	// senha vazia + mesmo servidor/porta/usuário: mantém (muda só o nome do remetente) e continua enviando
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, map[string]any{"senha": "", "remetente_nome": "Outro Nome"})), 200)
	r := c.do("POST", "/v1/config/emails/testar", formularioSMTP(srv, map[string]any{"senha": ""}))
	expect(t, r, 200)
	if len(srv.Mensagens()) != 1 {
		t.Fatalf("o teste deveria usar a senha guardada: %d mensagens", len(srv.Mensagens()))
	}

	// trocar o servidor sem digitar a senha de novo mandaria a senha guardada para outro destino: recusa
	atacante := servidorFalso(t, mailtest.Opcoes{STARTTLS: true})
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(atacante, map[string]any{"senha": ""})), 422)
	expect(t, c.do("POST", "/v1/config/emails/testar", formularioSMTP(atacante, map[string]any{"senha": ""})), 422)
	if atacante.Conexoes() != 0 {
		t.Fatal("conectou no servidor novo sem a senha ser digitada")
	}
	// e a configuração guardada continua a de antes
	if m := c.do("GET", "/v1/config/emails", nil).M(); m["host"] != srv.Host || int(m["porta"].(float64)) != srv.Porta {
		t.Fatalf("a configuração mudou: %v", m)
	}
}

func TestEmailConfigTesteVaiParaOProprioUsuarioESemGravar(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{STARTTLS: true, ExigeAuth: "loja:" + senhaSMTP})
	h.app.EmailConfig.Raizes = srv.Raizes
	c, email := h.empresa("Email Teste")

	r := c.do("POST", "/v1/config/emails/testar", formularioSMTP(srv, nil))
	expect(t, r, 200)
	if m := r.M(); m["enviado"] != true || !strings.EqualFold(m["destinatario"].(string), email) {
		t.Fatalf("teste: %s", r.Body)
	}
	ms := srv.Mensagens()
	if len(ms) != 1 || !strings.EqualFold(ms[0].Para, email) || !strings.Contains(ms[0].Dados, "teste") {
		t.Fatalf("o teste deveria ir só para o e-mail de quem pediu: %+v", ms)
	}
	// testar não grava nada
	if m := c.do("GET", "/v1/config/emails", nil).M(); m["modo"] != "sistema" || m["host"] != "" {
		t.Fatalf("o teste gravou a configuração: %v", m)
	}
	// servidor do sistema: o teste sai pela plataforma, para o mesmo usuário
	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	expect(t, c.do("POST", "/v1/config/emails/testar", map[string]any{"modo": "sistema"}), 200)
	todas := h.app.Mail.(*mail.Memoria).Todas()
	if len(todas) != antes+1 || !strings.EqualFold(todas[len(todas)-1].Para, email) {
		t.Fatalf("teste do sistema: %+v", todas)
	}
}

func TestEmailConfigTesteComLimite(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{})
	c, _ := h.empresa("Email Limite")
	f := formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""})
	for i := 0; i < 5; i++ {
		expect(t, c.do("POST", "/v1/config/emails/testar", f), 200)
	}
	if r := c.do("POST", "/v1/config/emails/testar", f); r.Status != 429 {
		t.Fatalf("o sexto teste seguido deveria ser barrado: %d %s", r.Status, r.Body)
	}
	if len(srv.Mensagens()) != 5 {
		t.Fatalf("mensagens: %d", len(srv.Mensagens()))
	}
}

// Falha do servidor próprio: erro claro, e o e-mail NÃO é reenviado pela plataforma.
func TestEmailConfigFalhaDoServidorProprioNaoCaiNaPlataforma(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{RecusaRcpt: true})
	c, _ := h.empresa("Email Falha")
	b := carregarBase(t, c)
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""})), 200)

	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	env := enviarCotacao(t, c, b, "vendas@espumil.nitrous.test")
	falhas, _ := env.M()["falhas"].([]any)
	if env.M()["enviados"].(float64) != 0 || len(falhas) != 1 || !strings.Contains(falhas[0].(string), "550") || strings.Contains(falhas[0].(string), srv.Host) {
		t.Fatalf("a falha deveria voltar clara e sem o endereço do servidor: %s", env.Body)
	}
	if n := len(h.app.Mail.(*mail.Memoria).Todas()); n != antes {
		t.Fatalf("caiu na plataforma em silêncio (antes %d, agora %d)", antes, n)
	}

	// o teste da tela também mostra o motivo
	r := c.do("POST", "/v1/config/emails/testar", formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""}))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "550") {
		t.Fatalf("teste sem motivo: %s", r.Body)
	}
}

func TestEmailConfigTimeout(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{Atraso: 4 * time.Second})
	h.app.EmailConfig.Timeout = 400 * time.Millisecond
	c, _ := h.empresa("Email Timeout")
	ini := time.Now()
	r := c.do("POST", "/v1/config/emails/testar", formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""}))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "a tempo") || time.Since(ini) > 3*time.Second {
		t.Fatalf("o teste deveria falhar rápido por tempo: %s (%v)", r.Body, time.Since(ini))
	}
}

func TestEmailConfigValidacao(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{})
	c, _ := h.empresa("Email Validacao")
	base := func(extra map[string]any) map[string]any {
		return formularioSMTP(srv, merge(map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""}, extra))
	}
	casos := map[string]map[string]any{
		"sem host":            {"host": ""},
		"host com url":        {"host": "https://smtp.exemplo.test"},
		"host com porta":      {"host": "smtp.exemplo.test:25"},
		"remetente inválido":  {"remetente_email": "isto não é e-mail"},
		"remetente com CRLF":  {"remetente_email": "a@b.test\r\nBcc: x@y.test"},
		"nome com quebra":     {"remetente_nome": "Loja\r\nBcc: x@y.test"},
		"nome com invisível":  {"remetente_nome": "Loja\u202eabc"},
		"senha com quebra":    {"usuario": "loja", "senha": "seg\r\nredo"},
		"segurança inválida":  {"seguranca": "ssl3"},
		"modo inválido":       {"modo": "outro"},
		"usuário sem senha":   {"usuario": "loja"},
		"porta zerada":        {"porta": 0},
		"remetente do outro?": {"remetente_email": "Fulano <a@b.test>"},
	}
	for nome, extra := range casos {
		if r := c.do("PUT", "/v1/config/emails", base(extra)); r.Status != 422 {
			t.Errorf("%s: esperava 422, veio %d: %s", nome, r.Status, r.Body)
		}
	}
	if m := c.do("GET", "/v1/config/emails", nil).M(); m["modo"] != "sistema" {
		t.Fatalf("uma validação gravou: %v", m)
	}
}

func merge(a, b map[string]any) map[string]any {
	for k, v := range b {
		a[k] = v
	}
	return a
}

// Em produção: nada de rede interna, só as portas de SMTP e sempre com criptografia.
func TestEmailConfigProducaoRecusaRedeInterna(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) {
		c.Env = "prod"
		c.JWTSecret = "segredo-de-producao-com-mais-de-trinta-e-dois-caracteres"
		c.FiscalKey = "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE="
	})
	confirmacao := &mail.Memoria{}
	h.app.IAM.ConfigurarConfirmacao(confirmacao, h.srv.URL)
	c, _ := empresaE11(h, "Email Prod")
	msgs := confirmacao.Todas()
	if len(msgs) != 1 {
		t.Fatalf("esperava um e-mail de confirmação, chegaram %d", len(msgs))
	}
	codigo := codigoE11.FindStringSubmatch(msgs[0].Corpo)
	if len(codigo) != 2 {
		t.Fatal("e-mail de confirmação sem código")
	}
	r := confirmarE11(c, codigo[1])
	expect(t, r, 200)
	c.token = r.M()["access_token"].(string)
	f := func(extra map[string]any) map[string]any {
		return merge(map[string]any{"modo": "proprio", "host": "smtp.exemplo.nitrous.test", "porta": 587, "seguranca": "starttls", "usuario": "u", "senha": "s",
			"remetente_email": "contato@loja.nitrous.test"}, extra)
	}
	// o teste de e-mail tem limite por usuário (5 por janela, mesmo recusado): ele confere só os 5 primeiros hosts
	for i, host := range []string{"127.0.0.1", "localhost", "10.0.0.8", "192.168.0.10", "169.254.169.254", "::1", "172.16.5.5", "100.64.0.9", "64:ff9b::a00:1", "198.18.0.1"} {
		r := c.do("PUT", "/v1/config/emails", f(map[string]any{"host": host}))
		if r.Status != 422 || !strings.Contains(string(r.Body), "interno") {
			t.Errorf("host %s: esperava 422 por endereço interno, veio %d %s", host, r.Status, r.Body)
		}
		if i < 5 {
			expect(t, c.do("POST", "/v1/config/emails/testar", f(map[string]any{"host": host})), 422)
		}
	}
	for _, porta := range []int{22, 80, 5432, 6379, 8080, 3306} {
		if r := c.do("PUT", "/v1/config/emails", f(map[string]any{"host": "8.8.8.8", "porta": porta})); r.Status != 422 {
			t.Errorf("porta %d aceita em produção: %d %s", porta, r.Status, r.Body)
		}
	}
	if r := c.do("PUT", "/v1/config/emails", f(map[string]any{"host": "8.8.8.8", "seguranca": "nenhuma"})); r.Status != 422 {
		t.Errorf("sem criptografia aceito em produção: %d %s", r.Status, r.Body)
	}
	// um servidor público, porta e criptografia certos: a configuração é aceita (nada é enviado ao salvar)
	expect(t, c.do("PUT", "/v1/config/emails", f(map[string]any{"host": "8.8.8.8"})), 200)
}

func TestEmailConfigPermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Email Permissao")
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)
	novo := func(nome string, perms []string) *client {
		r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": perms})
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": strings.ToLower(nome) + "@emailperm.nitrous.test", "lojas": []string{loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "senha-forte-123"}}), 201)
		return login(t, h, strings.ToLower(nome)+"@emailperm.nitrous.test", "senha-forte-123")
	}
	expect(t, h.anon().do("GET", "/v1/config/emails", nil), 401)
	sem := novo("Caixa", []string{"vendas.vendas.ver", "config.lojas"})
	for _, req := range [][2]string{{"GET", "/v1/config/emails"}, {"PUT", "/v1/config/emails"}, {"POST", "/v1/config/emails/testar"}} {
		if r := sem.do(req[0], req[1], map[string]any{"modo": "sistema"}); r.Status != 403 {
			t.Errorf("%s %s sem permissão: %d", req[0], req[1], r.Status)
		}
	}
	com := novo("Dona", []string{"config.email"})
	expect(t, com.do("GET", "/v1/config/emails", nil), 200)
	expect(t, com.do("PUT", "/v1/config/emails", map[string]any{"modo": "sistema"}), 200)
}

// A configuração de uma empresa não vale para outra, e a tabela é isolada por RLS.
func TestIsolamentoEmailConfig(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{})
	h.app.EmailConfig.Raizes = srv.Raizes
	a, _ := h.empresa("Email Iso A")
	b, _ := h.empresa("Email Iso B")
	base := carregarBase(t, b)
	expect(t, a.do("PUT", "/v1/config/emails", formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""})), 200)

	if m := b.do("GET", "/v1/config/emails", nil).M(); m["modo"] != "sistema" || m["host"] != "" {
		t.Fatalf("a empresa B viu a configuração da A: %v", m)
	}
	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	enviarCotacao(t, b, base, "vendas@espumil.nitrous.test")
	if len(srv.Mensagens()) != 0 || len(h.app.Mail.(*mail.Memoria).Todas()) != antes+1 {
		t.Fatal("o e-mail da empresa B saiu pelo servidor da A")
	}

	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM email_config`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou: o papel da aplicação sem tenant viu %d linhas (%v)", n, err)
	}
	var tenantA, tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Email Iso A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Email Iso B'`).Scan(&tenantB)
	tx, err := h.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantB); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM email_config`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a empresa B viu %d linha(s) da A (%v)", n, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO email_config (tenant_id, host, porta, seguranca, remetente_email) VALUES ($1, 'x', 25, 'nenhuma', 'a@b.test')`, tenantA); err == nil {
		t.Error("a empresa B conseguiu gravar uma configuração para a A")
	}
	// a senha cifrada para uma empresa não abre em outra (o tenant é o contexto autenticado)
}

// Os e-mails de segurança saem sempre pela plataforma, mesmo com o servidor próprio ligado.
func TestEmailConfigEmailsDeSegurancaSaemPelaPlataforma(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{})
	c, email := h.empresa("Email Seguranca")
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""})), 200)

	expect(t, pedirLink(h, email), 200)
	tokenDoEmail(t, h, email, 1) // o link chegou na plataforma
	if n := srv.Conexoes(); n != 0 {
		t.Fatalf("o e-mail de redefinição de senha passou pelo servidor da empresa (%d conexões)", n)
	}
}

// Regressão: o roteador abria uma 2ª transação dentro da transação do envio; com o pool pequeno, dois envios
// simultâneos seguravam as duas conexões e a API travava. Agora a configuração é lida antes da transação.
func enviosSimultaneosSemTravar(t *testing.T, c *client, b base, n int) {
	t.Helper()
	ids := make([]string, n)
	for i := range ids {
		ids[i] = novaCotacao(t, c, b, "vendas@espumil.nitrous.test")
	}
	status := make([]int, n)
	feito := make(chan struct{})
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest("POST", c.h.srv.URL+"/v1/cotacoes/"+id+"/enviar", strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+c.token)
			if res, err := http.DefaultClient.Do(req); err == nil {
				status[i] = res.StatusCode
				res.Body.Close()
			}
		}()
	}
	go func() { wg.Wait(); close(feito) }()
	select {
	case <-feito:
	case <-time.After(20 * time.Second):
		t.Fatal("os envios simultâneos travaram (transação dentro de transação com o pool pequeno)")
	}
	for i, st := range status {
		if st != 200 {
			t.Fatalf("envio %d respondeu %d", i, st)
		}
	}
}

func TestEmailConfigEnviosSimultaneosNaoTravamOPool(t *testing.T) {
	h := setupPool(t, 2, nil)
	c, _ := h.empresa("Email Pool Sistema")
	b := carregarBase(t, c)
	enviosSimultaneosSemTravar(t, c, b, 4)
}

func TestEmailConfigEnviosSimultaneosComServidorProprioLentoNaoTravamOPool(t *testing.T) {
	h := setupPool(t, 2, nil)
	srv := servidorFalso(t, mailtest.Opcoes{Atraso: 1500 * time.Millisecond})
	c, _ := h.empresa("Email Pool Proprio")
	b := carregarBase(t, c)
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""})), 200)
	ini := time.Now()
	enviosSimultaneosSemTravar(t, c, b, 4)
	if len(srv.Mensagens()) != 4 {
		t.Fatalf("mensagens no servidor próprio: %d", len(srv.Mensagens()))
	}
	// com o envio fora da transação, a conexão do banco fica livre durante a espera pelo servidor lento
	if time.Since(ini) > 15*time.Second {
		t.Fatalf("demorou demais: %v", time.Since(ini))
	}
}

// O limite de testes é por usuário (não por empresa): outro usuário da mesma empresa não é barrado pelo primeiro.
func TestEmailConfigLimiteDeTesteEhPorUsuario(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{})
	c, _ := h.empresa("Email Limite Usuario")
	f := formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""})
	for i := 0; i < 5; i++ {
		expect(t, c.do("POST", "/v1/config/emails/testar", f), 200)
	}
	expect(t, c.do("POST", "/v1/config/emails/testar", f), 429)
	// o limite vem antes de qualquer DNS: mesmo um host que nem existe é barrado com 429, sem consulta
	semDNS := formularioSMTP(srv, map[string]any{"host": "nao-existe.invalido", "seguranca": "nenhuma", "usuario": "", "senha": ""})
	expect(t, c.do("POST", "/v1/config/emails/testar", semDNS), 429)
	outro, _ := usuarioNoGrupo(t, h, c, "Config Email", []string{"config.email"})
	expect(t, outro.do("POST", "/v1/config/emails/testar", f), 200)
}

// Erro de formulário (porta, senha faltando) vem antes do limite e não gasta tentativa.
func TestEmailConfigErroDeFormularioNaoGastaTentativa(t *testing.T) {
	h := setup(t)
	srv := servidorFalso(t, mailtest.Opcoes{})
	c, _ := h.empresa("Email Limite Formulario")
	f := formularioSMTP(srv, map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""})
	sem := map[string]any{"seguranca": "nenhuma", "usuario": "", "senha": ""}
	portaRuim := formularioSMTP(srv, merge(map[string]any{"porta": 70000}, sem))
	semSenha := formularioSMTP(srv, merge(map[string]any{"seguranca": "nenhuma", "usuario": "u", "senha": ""}, nil))
	for i := 0; i < 8; i++ {
		expect(t, c.do("POST", "/v1/config/emails/testar", portaRuim), 422)
		expect(t, c.do("POST", "/v1/config/emails/testar", semSenha), 422)
	}
	for i := 0; i < 5; i++ {
		expect(t, c.do("POST", "/v1/config/emails/testar", f), 200)
	}
}
