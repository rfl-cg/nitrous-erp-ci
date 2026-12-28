package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/integracoes/emailoauth"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mail/mailtest"
)

// CON-09: e-mails da empresa pelo Gmail ou Outlook dela (OAuth, só envio). O Google e a Microsoft são o falso do pacote integracoes/emailoauth
// (HTTP de verdade); nada aqui chama a rede.

func setupEmailOAuth(t *testing.T) (*harness, *emailoauth.ProvedorFalso) {
	t.Helper()
	f := emailoauth.NovoFalso("g-client", "g-secret")
	f.ClientIDMS, f.ClientSecretMS = "m-client", "m-secret"
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	h := setupCfg(t, func(c *config.Config) {
		c.PublicURL, c.AppURL = "https://api.nitrous.test", "https://app.nitrous.test"
		c.GoogleOAuthClientID, c.GoogleOAuthClientSecret = "g-client", "g-secret"
		c.MSOAuthClientID, c.MSOAuthClientSecret = "m-client", "m-secret"
		c.EmailOAuthURL = srv.URL
	})
	return h, f
}

// conectarEmail faz o OAuth inteiro pela Central (iniciar, autorizar no falso, retorno com o cookie do nonce).
func conectarEmail(t *testing.T, h *harness, c *client, provedor string) {
	t.Helper()
	conectarOAuth(t, h, c, provedor, provedor)
}

// conectarOAuth é o OAuth inteiro de um provedor da Central; rota é o último trecho da URL de retorno (o mesmo id, salvo o Google Agenda).
func conectarOAuth(t *testing.T, h *harness, c *client, provedor, rota string) {
	t.Helper()
	if loc := percorrerOAuth(t, h, c, provedor, rota); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("o retorno deveria concluir a conexão: %s", loc)
	}
}

// percorrerOAuth faz o OAuth inteiro e devolve o endereço para onde o retorno mandou o navegador (conexao=ok ou a falha).
func percorrerOAuth(t *testing.T, h *harness, c *client, provedor, rota string) string {
	t.Helper()
	r := c.do("POST", "/v1/integracoes/provedores/"+provedor+"/conexoes/iniciar", map[string]any{})
	expect(t, r, 200)
	if r.M()["tipo"] != "oauth" {
		t.Fatalf("esperava OAuth: %s", r.Body)
	}
	var nonce string
	for _, ck := range (&http.Response{Header: r.Header}).Cookies() {
		if ck.Name == "nitrous_integ_nonce" {
			nonce = ck.Value
		}
	}
	res, err := semRedirecionar.Get(r.M()["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatalf("o falso deveria redirecionar: %d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	if loc.Path != "/v1/integracoes/retorno/"+rota {
		t.Fatalf("URL de retorno: %s", loc)
	}
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+loc.Path+"?"+loc.RawQuery, nil)
	req.AddCookie(&http.Cookie{Name: "nitrous_integ_nonce", Value: nonce})
	res, err = semRedirecionar.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("o retorno deveria redirecionar o navegador: %d", res.StatusCode)
	}
	return res.Header.Get("Location")
}

func transporteEmail(t *testing.T, c *client) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/config/emails/transporte", nil)
	expect(t, r, 200)
	return r.M()
}

func contaEmail(t *testing.T, c *client, provedor string) map[string]any {
	t.Helper()
	for _, x := range transporteEmail(t, c)["contas"].([]any) {
		if m := x.(map[string]any); m["provedor"] == provedor {
			return m
		}
	}
	t.Fatalf("conta %s ausente", provedor)
	return nil
}

func TestEmailOAuthConectarEscolherEEnviarPorTodosOsFluxos(t *testing.T) {
	h, f := setupEmailOAuth(t)
	c, _ := h.empresa("Email OAuth Gmail")
	b := carregarBase(t, c)

	if card := cartaoInteg(t, c, "gmail"); card["estado"] != "disponivel" || card["conector_pronto"] != true {
		t.Fatalf("o cartão do Gmail deveria estar pronto: %v", card)
	}
	if m := transporteEmail(t, c); m["transporte"] != "sistema" {
		t.Fatalf("padrão: %v", m)
	}
	// sem conta conectada não dá para escolher o Gmail, nem o SMTP sem configuração
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 409)
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "smtp"}), 409)

	conectarEmail(t, h, c, "gmail")

	// só escopo de envio: o Nitrous nunca pede leitura
	if len(f.Autorizacoes) != 1 {
		t.Fatalf("autorizações: %d", len(f.Autorizacoes))
	}
	escopos := strings.Fields(f.Autorizacoes[0].Get("scope"))
	for _, e := range escopos {
		if e != "https://www.googleapis.com/auth/gmail.send" && e != "openid" && e != "email" {
			t.Fatalf("escopo que não é só de envio: %s", e)
		}
	}
	if f.Autorizacoes[0].Get("code_challenge_method") != "S256" || f.Autorizacoes[0].Get("code_challenge") == "" {
		t.Fatal("a autorização pela Central deveria levar o desafio PKCE")
	}
	if f.Autorizacoes[0].Get("access_type") != "offline" {
		t.Fatal("sem access_type=offline o Google não entrega o refresh token")
	}
	// o token nunca fica em claro no banco
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE position('refresh-google'::bytea in cifrado) > 0 OR position('acesso-google'::bytea in cifrado) > 0`) != 0 {
		t.Fatal("token em claro no banco")
	}
	conta := contaEmail(t, c, "gmail")
	if conta["estado"] != "conectada" || conta["email"] != "loja@nitrous.test" {
		t.Fatalf("conta: %v", conta)
	}

	r := c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail", "remetente_nome": "Loja do Zé"})
	expect(t, r, 200)
	if r.M()["transporte"] != "gmail" {
		t.Fatalf("escolha: %s", r.Body)
	}
	memoria := h.app.Mail.(*mail.Memoria)
	antes := len(memoria.Todas())

	// um e-mail qualquer do sistema (cotação ao fornecedor) sai pela conta conectada, e NÃO pelo servidor da plataforma
	env := enviarCotacao(t, c, b, "vendas@espumil.nitrous.test")
	if env.M()["enviados"].(float64) != 1 {
		t.Fatalf("envio: %s", env.Body)
	}
	envios := f.Envios()
	if len(envios) != 1 || envios[0].Provedor != "gmail" {
		t.Fatalf("deveria sair pelo Gmail: %+v", envios)
	}
	for _, trecho := range []string{"From: =?utf-8?q?Loja_do_Z=C3=A9?= <loja@nitrous.test>", "To: <vendas@espumil.nitrous.test>", "MIME-Version: 1.0"} {
		if !strings.Contains(envios[0].MIME, trecho) {
			t.Fatalf("falta %q na mensagem:\n%s", trecho, envios[0].MIME)
		}
	}
	if len(memoria.Todas()) != antes {
		t.Fatal("não pode usar o servidor da plataforma com o Gmail escolhido")
	}

	// teste de envio ao próprio usuário
	rt := c.do("POST", "/v1/config/emails/transporte/testar", map[string]any{"transporte": "gmail"})
	expect(t, rt, 200)
	if rt.M()["enviado"] != true || rt.M()["remetente"] != "loja@nitrous.test" {
		t.Fatalf("teste: %s", rt.Body)
	}

	// voltar ao servidor do sistema desfaz a escolha
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "sistema"}), 200)
	enviarCotacao(t, c, b, "outro@espumil.nitrous.test")
	if len(f.Envios()) != 2 || len(memoria.Todas()) != antes+1 {
		t.Fatalf("de volta ao sistema: gmail=%d memoria=%d", len(f.Envios()), len(memoria.Todas())-antes)
	}

	// salvar o SMTP pelo formulário antigo também troca a escolha (uma só)
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 200)
	srv := servidorFalso(t, mailtest.Opcoes{STARTTLS: true})
	expect(t, c.do("PUT", "/v1/config/emails", formularioSMTP(srv, nil)), 200)
	if m := transporteEmail(t, c); m["transporte"] != "smtp" {
		t.Fatalf("salvar o SMTP deveria desfazer o Gmail: %v", m["transporte"])
	}
}

func TestEmailOAuthOutlookRenovaTokenEGiraRefresh(t *testing.T) {
	h, f := setupEmailOAuth(t)
	f.Expira = 60 // vence em menos de 10 minutos: toda vez que o envio pede o token, ele é renovado
	c, _ := h.empresa("Email OAuth Outlook")
	b := carregarBase(t, c)
	conectarEmail(t, h, c, "outlook")
	for _, e := range strings.Fields(f.Autorizacoes[0].Get("scope")) {
		if e != "Mail.Send" && e != "offline_access" && e != "openid" && e != "email" {
			t.Fatalf("escopo que não é só de envio: %s", e)
		}
	}
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "outlook"}), 200)
	for i := 0; i < 3; i++ {
		enviarCotacao(t, c, b, "vendas@espumil.nitrous.test")
	}
	if n := f.Contagem("renovacao"); n < 3 {
		t.Fatalf("deveria renovar a cada envio: %d", n)
	}
	envios := f.Envios()
	if len(envios) != 3 || envios[0].Provedor != "outlook" {
		t.Fatalf("envios: %+v", envios)
	}
	// a Microsoft entrega um refresh token novo a cada renovação, e ele foi guardado (os 3 envios passaram)
	if envios[0].Bearer == envios[2].Bearer {
		t.Fatal("cada envio deveria usar o acesso recém-renovado")
	}
	msg := envios[0].Graph["message"].(map[string]any)
	if msg["subject"] == "" {
		t.Fatalf("assunto vazio: %v", msg)
	}
}

func TestEmailOAuthAutorizacaoRevogadaNaoTrocaDeServidor(t *testing.T) {
	h, f := setupEmailOAuth(t)
	f.Expira = 60
	c, _ := h.empresa("Email OAuth Revogado")
	b := carregarBase(t, c)
	conectarEmail(t, h, c, "gmail")
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 200)
	memoria := h.app.Mail.(*mail.Memoria)
	antes := len(memoria.Todas())

	f.Revogar() // a pessoa tirou a permissão no Google

	r := c.do("POST", "/v1/cotacoes/"+novaCotacao(t, c, b, "vendas@espumil.nitrous.test")+"/enviar", map[string]any{})
	if r.Status == 200 && r.M()["enviados"] != nil && r.M()["enviados"].(float64) > 0 {
		t.Fatalf("não deveria enviar com a autorização revogada: %s", r.Body)
	}
	h.app.EmailOAuth.Esperar()
	if len(memoria.Todas()) != antes {
		t.Fatal("o e-mail NÃO pode cair no servidor da plataforma")
	}
	if len(f.Envios()) != 0 {
		t.Fatal("nada deveria ter saído pelo Gmail")
	}
	conta := contaEmail(t, c, "gmail")
	if conta["estado"] != "reconectar" || !strings.Contains(conta["erro"].(string), "novamente na Central de integrações") {
		t.Fatalf("a conta deveria pedir para reconectar: %v", conta)
	}
	if contar(t, h, `SELECT count(*) FROM notificacoes WHERE aviso = 'email_envio_falhou'`) < 1 {
		t.Fatal("deveria avisar no sino de quem administra")
	}
	if contar(t, h, `SELECT count(*) FROM integracoes_eventos WHERE tipo = 'envio' AND resultado = 'falhou'`) < 1 {
		t.Fatal("a falha deveria aparecer na atividade da integração")
	}
	// não dá para escolher a conta que precisa reconectar
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 409)
	// o teste de envio explica o problema, sem vazar token
	rt := c.do("POST", "/v1/config/emails/transporte/testar", map[string]any{"transporte": "gmail"})
	expect(t, rt, 409)
	if strings.Contains(string(rt.Body), "refresh-google") || strings.Contains(string(rt.Body), "acesso-google") {
		t.Fatal("o token vazou na resposta")
	}
}

func TestEmailOAuthLimiteDeEnvioAvisaEVolta(t *testing.T) {
	h, f := setupEmailOAuth(t)
	c, _ := h.empresa("Email OAuth Quota")
	b := carregarBase(t, c)
	conectarEmail(t, h, c, "gmail")
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 200)
	memoria := h.app.Mail.(*mail.Memoria)
	antes := len(memoria.Todas())

	f.Quota = true
	rt := c.do("POST", "/v1/config/emails/transporte/testar", map[string]any{"transporte": "gmail"})
	expect(t, rt, 409)
	if !strings.Contains(string(rt.Body), "limite de envio") {
		t.Fatalf("deveria explicar o limite: %s", rt.Body)
	}
	h.app.EmailOAuth.Esperar()
	if conta := contaEmail(t, c, "gmail"); conta["estado"] != "erro" {
		t.Fatalf("estado: %v", conta)
	}
	if contar(t, h, `SELECT count(*) FROM notificacoes WHERE aviso = 'email_envio_falhou'`) != 1 {
		t.Fatal("um aviso no sino")
	}
	// de novo no mesmo período: o aviso não repete
	c.do("POST", "/v1/config/emails/transporte/testar", map[string]any{"transporte": "gmail"})
	h.app.EmailOAuth.Esperar()
	if contar(t, h, `SELECT count(*) FROM notificacoes WHERE aviso = 'email_envio_falhou'`) != 1 {
		t.Fatal("o aviso não pode repetir a cada tentativa")
	}
	// um e-mail de verdade também não cai na plataforma
	c.do("POST", "/v1/cotacoes/"+novaCotacao(t, c, b, "vendas@espumil.nitrous.test")+"/enviar", map[string]any{})
	if len(memoria.Todas()) != antes {
		t.Fatal("não pode trocar de servidor sozinho")
	}
	// o limite passou: volta a enviar e a conta fica saudável
	f.Quota = false
	expect(t, c.do("POST", "/v1/config/emails/transporte/testar", map[string]any{"transporte": "gmail"}), 200)
	h.app.EmailOAuth.Esperar()
	if conta := contaEmail(t, c, "gmail"); conta["estado"] != "conectada" || conta["ultimo_envio_ok_em"] == nil {
		t.Fatalf("depois do limite: %v", conta)
	}
}

// A saúde da conta é gravada em segundo plano, então a falha e o sucesso podem chegar ao banco fora de ordem. Vale o instante em que
// cada coisa aconteceu, não o da gravação (corrida do TestEmailOAuthLimiteDeEnvioAvisaEVolta).
func TestEmailOAuthSaudeDaContaValeOInstanteDoFato(t *testing.T) {
	h, _ := setupEmailOAuth(t)
	c, _ := h.empresa("Email OAuth Ordem")
	conectarEmail(t, h, c, "gmail")
	ctx := tenantCtx(t, h, "Email OAuth Ordem")
	id := uuid.MustParse(contaEmail(t, c, "gmail")["conexao_id"].(string))
	integ := h.app.Integracoes
	t0 := time.Now().Add(-time.Hour)
	estado := func() string { return contaEmail(t, c, "gmail")["estado"].(string) }

	// falha (t0+1) gravada DEPOIS do sucesso (t0+2): o sucesso mais novo vence
	integ.MarcarSyncEm(ctx, id, t0.Add(2*time.Minute))
	integ.MarcarErroEm(ctx, id, "erro", "limite", t0.Add(time.Minute))
	if e := estado(); e != "conectada" {
		t.Fatalf("a falha atrasada derrubou a conta que já voltou: %s", e)
	}
	// falha (t0+3) gravada antes do sucesso atrasado (t0+2): a falha mais nova continua
	integ.MarcarErroEm(ctx, id, "erro", "limite", t0.Add(3*time.Minute))
	integ.MarcarSyncEm(ctx, id, t0.Add(2*time.Minute))
	if e := estado(); e != "erro" {
		t.Fatalf("o sucesso atrasado apagou uma falha mais nova: %s", e)
	}
	// o sucesso seguinte (t0+4) limpa
	integ.MarcarSyncEm(ctx, id, t0.Add(4*time.Minute))
	if conta := contaEmail(t, c, "gmail"); conta["estado"] != "conectada" || conta["erro"] != nil && conta["erro"] != "" {
		t.Fatalf("o sucesso mais novo deveria limpar o erro: %v", conta)
	}
	// duas falhas fora de ordem: a mais nova (t0+6) fica, e o sucesso entre elas (t0+5,5) não limpa
	integ.MarcarErroEm(ctx, id, "erro", "falha nova", t0.Add(6*time.Minute))
	integ.MarcarErroEm(ctx, id, "erro", "falha antiga", t0.Add(5*time.Minute))
	integ.MarcarSyncEm(ctx, id, t0.Add(5*time.Minute+30*time.Second))
	if conta := contaEmail(t, c, "gmail"); conta["estado"] != "erro" || conta["erro"] != "falha nova" {
		t.Fatalf("a falha atrasada sobrescreveu a mais nova (ou o sucesso do meio limpou): %v", conta)
	}
}

func TestEmailOAuthReconectarAMesmaContaContinuaEnviando(t *testing.T) {
	h, f := setupEmailOAuth(t)
	c, _ := h.empresa("Email OAuth Reconectar")
	conectarEmail(t, h, c, "gmail")
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 200)
	desconectar := func() {
		t.Helper()
		expect(t, c.do("POST", "/v1/integracoes/conexoes/"+contaEmail(t, c, "gmail")["conexao_id"].(string)+"/desconectar", nil), 204)
	}
	testar := func() resp {
		return c.do("POST", "/v1/config/emails/transporte/testar", map[string]any{"transporte": "gmail"})
	}

	// a mesma conta conectada de novo (outra linha na Central): o envio continua, sem salvar de novo
	desconectar()
	conectarEmail(t, h, c, "gmail")
	expect(t, testar(), 200)
	if len(f.Envios()) != 1 || contaEmail(t, c, "gmail")["estado"] != "conectada" {
		t.Fatalf("deveria enviar pela conta reconectada: %d %v", len(f.Envios()), contaEmail(t, c, "gmail"))
	}

	// outra conta não assume sozinha: a tela avisa, e salvar a escolhe
	desconectar()
	f.Email = "outra@nitrous.test"
	conectarEmail(t, h, c, "gmail")
	conta := contaEmail(t, c, "gmail")
	if conta["estado"] != "erro" || !strings.Contains(conta["erro"].(string), "Salve") {
		t.Fatalf("a tela deveria dizer que a escolhida saiu: %v", conta)
	}
	expect(t, c.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 200)
	expect(t, testar(), 200)
	if conta = contaEmail(t, c, "gmail"); conta["email"] != "outra@nitrous.test" || conta["estado"] != "conectada" {
		t.Fatalf("depois de salvar: %v", conta)
	}
}

func TestEmailOAuthIsolamentoEntreEmpresas(t *testing.T) {
	h, f := setupEmailOAuth(t)
	a, _ := h.empresa("Email OAuth Iso A")
	b, _ := h.empresa("Email OAuth Iso B")
	conectarEmail(t, h, a, "gmail")
	expect(t, a.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 200)

	if conta := contaEmail(t, b, "gmail"); conta["estado"] != "nao_conectada" || conta["email"] != "" {
		t.Fatalf("a B não pode ver a conta da A: %v", conta)
	}
	if m := transporteEmail(t, b); m["transporte"] != "sistema" {
		t.Fatalf("a B continua no sistema: %v", m)
	}
	expect(t, b.do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "gmail"}), 409)
	expect(t, b.do("POST", "/v1/config/emails/transporte/testar", map[string]any{"transporte": "gmail"}), 409)
	// o e-mail da B sai pelo servidor dela, nunca pela conta da A
	cb := carregarBase(t, b)
	enviarCotacao(t, b, cb, "vendas@espumil.nitrous.test")
	if len(f.Envios()) != 0 {
		t.Fatal("o e-mail da B saiu pela conta da A")
	}

	var tenantA, tenantB uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'Email OAuth Iso A'`).Scan(&tenantA); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'Email OAuth Iso B'`).Scan(&tenantB); err != nil {
		t.Fatal(err)
	}
	for _, tabela := range []string{"email_transporte", "integracoes_conexoes"} {
		txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	// a FK composta barra apontar a conexão da A numa linha da B
	var conexaoA uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM integracoes_conexoes WHERE tenant_id = $1 AND provedor = 'gmail'`, tenantA).Scan(&conexaoA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO email_transporte (tenant_id, transporte, conexao_id) VALUES ($1, 'gmail', $2)`, tenantB, conexaoA); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("a FK composta deveria barrar a conexão da A numa linha da B: %v", err)
	}
}

func TestEmailOAuthSemPermissaoEOutroFalhoNaoVaza(t *testing.T) {
	h, _ := setupEmailOAuth(t)
	expect(t, h.anon().do("GET", "/v1/config/emails/transporte", nil), 401)
	expect(t, h.anon().do("PUT", "/v1/config/emails/transporte", map[string]any{"transporte": "sistema"}), 401)
}
