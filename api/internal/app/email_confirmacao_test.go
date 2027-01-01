package app_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const senhaE11 = "senha-forte-123"

var codigoE11 = regexp.MustCompile(`Seu código: ([0-9]{6})`)
var linkE11 = regexp.MustCompile(`/confirmar-email\?token=([A-Za-z0-9_.-]+)`)

func empresaE11(h *harness, nome string) (*client, string) {
	h.t.Helper()
	email := fmt.Sprintf("admin-e11-%d@nitrous.test", seq.Add(1))
	r := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]string{
		"empresa": nome, "nome": "Admin " + nome, "email": email, "senha": senhaE11,
	})
	expect(h.t, r, 200)
	return &client{h: h, token: r.M()["access_token"].(string)}, email
}

func mensagemE11(t *testing.T, h *harness, email string) (string, string) {
	t.Helper()
	msgs := mensagensPara(h, email)
	if len(msgs) == 0 {
		t.Fatal("e-mail de confirmação não enviado")
	}
	msg := msgs[len(msgs)-1]
	codigo, link := codigoE11.FindStringSubmatch(msg.Corpo), linkE11.FindStringSubmatch(msg.Corpo)
	if len(codigo) != 2 || len(link) != 2 || !strings.Contains(msg.HTML, codigo[1]) || !strings.Contains(msg.HTML, link[1]) {
		t.Fatal("e-mail de confirmação sem código ou botão")
	}
	return codigo[1], link[1]
}

func confirmarE11(c *client, codigo string) resp {
	return c.do("POST", "/v1/auth/email/confirmar?modo=token", map[string]string{"codigo": codigo})
}

func TestE11CadastroBloqueadoAteConfirmar(t *testing.T) {
	h := setup(t)
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	c, email := empresaE11(h, "Confirmacao bloqueada")
	for _, endpoint := range []struct{ metodo, caminho string }{
		{"GET", "/v1/auth/me"},
		{"GET", "/v1/funcionarios"},
		{"POST", "/v1/chaves-api"},
		{"POST", "/v1/oauth/consentimento"},
	} {
		r := c.do(endpoint.metodo, endpoint.caminho, nil)
		expect(t, r, 403)
		if r.M()["type"] != "/problemas/email-nao-confirmado" || !strings.Contains(r.Header.Get("Content-Type"), "application/problem+json") {
			t.Fatalf("problema inválido: %s", r.Body)
		}
	}
	codigo, link := mensagemE11(t, h, email)
	r := confirmarE11(c, codigo)
	expect(t, r, 200)
	expect(t, c.do("GET", "/v1/auth/me", nil), 403)
	c.token = r.M()["access_token"].(string)
	expect(t, c.do("GET", "/v1/auth/me", nil), 200)
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 409)
}

func TestE11LinkConfirmadoSoPorPost(t *testing.T) {
	h := setup(t)
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	c, email := empresaE11(h, "Confirmacao link")
	codigo, link := mensagemE11(t, h, email)
	// O endereço do app é uma rota web e o endpoint da API só recebe POST.
	expect(t, h.anon().do("GET", "/v1/auth/email/link?token="+link, nil), 405)
	expect(t, c.do("GET", "/v1/auth/me", nil), 403)
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 204)
	expect(t, confirmarE11(c, codigo), 403)
	r := tentaLogin(h, email, senhaE11)
	expect(t, r, 200)
	if r.M()["confirmacao_email"] != nil {
		t.Fatal("login segue com confirmação pendente")
	}
}

func TestE11ExpiracaoTentativasELimites(t *testing.T) {
	h := setup(t)
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	agora := time.Now()
	h.app.IAM.Now = func() time.Time { return agora }
	c, email := empresaE11(h, "Confirmacao limites")
	anterior, link := mensagemE11(t, h, email)
	reenviar := func() resp { return c.do("POST", "/v1/auth/email/reenviar", nil) }
	expect(t, reenviar(), 429)
	agora = agora.Add(time.Minute)
	expect(t, reenviar(), 200)
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 409)
	novo, _ := mensagemE11(t, h, email)
	errado := anterior
	if errado == novo {
		errado = "000000"
		if errado == novo {
			errado = "000001"
		}
	}
	for range 4 {
		expect(t, confirmarE11(c, errado), 422)
	}
	expect(t, confirmarE11(c, errado), 409)
	expect(t, confirmarE11(c, novo), 409)
	for range 3 {
		agora = agora.Add(time.Minute)
		expect(t, reenviar(), 200)
	}
	agora = agora.Add(time.Minute)
	r := reenviar()
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("limite sem Retry-After")
	}
	atual, link := mensagemE11(t, h, email)
	agora = agora.Add(15 * time.Minute)
	expect(t, confirmarE11(c, atual), 409)
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 409)
}

func TestE11TrocaEnderecoEFuncionarioComSenhaInicial(t *testing.T) {
	h := setup(t)
	admin, _ := empresaE11(h, "Confirmacao troca")
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	agora := time.Now()
	h.app.IAM.Now = func() time.Time { return agora }
	antigo, novo := "func.e11@nitrous.test", "novo.e11@nitrous.test"
	body := map[string]any{
		"nome": "Pessoa E-11", "email": antigo, "lojas": []any{meDe(t, admin)["loja_atual"].(map[string]any)["id"]},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupoID(t, admin, "Vendedor"), "senha": senhaE11},
	}
	r := admin.do("POST", "/v1/funcionarios", body)
	expect(t, r, 201)
	endpoint := "/v1/funcionarios/" + r.M()["id"].(string)
	r = tentaLogin(h, antigo, senhaE11)
	expect(t, r, 200)
	if r.M()["confirmacao_email"] != nil || len(mensagensPara(h, antigo)) != 0 {
		t.Fatal("funcionário com senha inicial pediu confirmação")
	}
	body["email"] = novo
	delete(body["acesso"].(map[string]any), "senha")
	r = admin.do("PUT", endpoint, body)
	expect(t, r, 200)
	if r.M()["email_pendente"] != novo || r.M()["email"] != antigo {
		t.Fatalf("troca não ficou pendente: %s", r.Body)
	}
	expect(t, tentaLogin(h, novo, senhaE11), 401)
	r = tentaLogin(h, antigo, senhaE11)
	expect(t, r, 200)
	c := &client{h: h, token: r.M()["access_token"].(string)}
	expect(t, c.do("GET", "/v1/auth/me", nil), 200)
	expect(t, admin.do("POST", endpoint+"/email/reenviar", nil), 429)
	agora = agora.Add(time.Minute)
	expect(t, admin.do("POST", endpoint+"/email/reenviar", nil), 204)
	_, link := mensagemE11(t, h, novo)
	expect(t, admin.do("POST", endpoint+"/email/cancelar", nil), 204)
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 409)
	agora = agora.Add(time.Minute)
	expect(t, admin.do("PUT", endpoint, body), 200)
	codigo, _ := mensagemE11(t, h, novo)
	expect(t, confirmarE11(c, codigo), 200)
	expect(t, tentaLogin(h, antigo, senhaE11), 401)
	expect(t, tentaLogin(h, novo, senhaE11), 200)
	if len(mensagensPara(h, antigo)) != 3 {
		t.Fatal("aviso de troca não chegou ao endereço antigo")
	}
}

func TestE11RedefinicaoConfirma(t *testing.T) {
	h := setup(t)
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	c, email := empresaE11(h, "Confirmacao redefinicao")
	codigo, _ := mensagemE11(t, h, email)
	expect(t, pedirLink(h, email), 200)
	token := tokenDoEmail(t, h, email, 2)
	expect(t, redefinir(h, token, senhaNova), 204)
	expect(t, confirmarE11(c, codigo), 403)
	r := tentaLogin(h, email, senhaNova)
	expect(t, r, 200)
	c.token = r.M()["access_token"].(string)
	expect(t, c.do("GET", "/v1/auth/me", nil), 200)
}

func TestIsolamentoEmailCodigos(t *testing.T) {
	h := setup(t)
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	a, _ := empresaE11(h, "E11 isolada A")
	b, _ := empresaE11(h, "E11 isolada B")
	ctx := context.Background()
	pa, err := h.app.IAM.Verify(ctx, a.token)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := h.app.IAM.Verify(ctx, b.token)
	if err != nil {
		t.Fatal(err)
	}
	err = h.api.Tx(authctx.With(ctx, pa), func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM email_codigos`).Scan(&n); err != nil {
			return err
		}
		if n != 1 {
			t.Fatalf("visíveis na empresa A: %d", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO email_codigos (id, tenant_id, user_id, destino, codigo_hash, criado_em, expira_em, encerrado)
		VALUES ($1,$2,$3,'isolamento@nitrous.test','x',now(),now(),true)`, uuid.New(), pa.TenantID, pb.UserID)
	if err == nil {
		t.Fatal("FK composta aceitou usuário de outra empresa")
	}
}

func TestE11LoginRenovaCodigoETrocaAntesDeConfirmar(t *testing.T) {
	h := setup(t)
	legado, legadoEmail := empresaE11(h, "Conta confirmada")
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	expect(t, legado.do("GET", "/v1/auth/me", nil), 200)
	r := tentaLogin(h, legadoEmail, senhaE11)
	expect(t, r, 200)
	if r.M()["confirmacao_email"] != nil {
		t.Fatal("conta já confirmada foi bloqueada")
	}
	c, email := empresaE11(h, "Confirmacao troca cadastro")
	codigo, link := mensagemE11(t, h, email)
	r = tentaLogin(h, email, senhaE11)
	expect(t, r, 200)
	c.token = r.M()["access_token"].(string)
	novoCodigo, _ := mensagemE11(t, h, email)
	if novoCodigo == codigo {
		t.Fatal("login manteve código anterior")
	}
	expect(t, confirmarE11(c, codigo), 422)
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 409)
	novo := "cadastro.corrigido@nitrous.test"
	expect(t, c.do("POST", "/v1/auth/email/trocar", map[string]string{"email": novo, "senha_atual": senhaE11}), 200)
	expect(t, tentaLogin(h, novo, senhaE11), 401)
	expect(t, confirmarE11(c, novoCodigo), 422)
	codigo, _ = mensagemE11(t, h, novo)
	expect(t, confirmarE11(c, codigo), 200)
	expect(t, tentaLogin(h, email, senhaE11), 401)
	expect(t, tentaLogin(h, novo, senhaE11), 200)
}

func TestE11RedefinicaoCancelaTrocaPendente(t *testing.T) {
	h := setup(t)
	admin, email := empresaE11(h, "Redefinicao e troca E11")
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	lista := admin.do("GET", "/v1/funcionarios", nil)
	expect(t, lista, 200)
	proprio := lista.M()["items"].([]any)[0].(map[string]any)["id"].(string)
	caminho := "/v1/funcionarios/" + proprio
	ficha := admin.do("GET", caminho, nil)
	expect(t, ficha, 200)
	dados := ficha.M()
	for _, campo := range []string{"id", "codigo", "foto_id", "codigo_gerente_definido", "criado_em", "atualizado_em", "proprio"} {
		delete(dados, campo)
	}
	novo := "troca.revogada@nitrous.test"
	dados["email"] = novo
	dados["senha_atual"] = senhaE11
	expect(t, admin.do("PUT", caminho, dados), 200)
	_, link := mensagemE11(t, h, novo)
	token := pedeELe(t, h, email, 2) // o aviso no endereço antigo chegou primeiro
	expect(t, redefinir(h, token, senhaNova), 204)
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 409)
	expect(t, tentaLogin(h, email, senhaNova), 200)
	expect(t, tentaLogin(h, novo, senhaNova), 401)
}

func TestE11TrocaCadastroLimitesSemSondagem(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteIPPorMin = 6 })
	_, registrado := empresaE11(h, "Ocupado E11")
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	c, _ := empresaE11(h, "Pendente E11")
	trocar := func(email, senha string) resp {
		return c.do("POST", "/v1/auth/email/trocar", map[string]string{"email": email, "senha_atual": senha})
	}
	expect(t, trocar(registrado, "incorreta"), 422)
	for i, email := range []string{registrado, "livre1@nitrous.test", "livre2@nitrous.test", "livre3@nitrous.test"} {
		r := trocar(email, senhaE11)
		expect(t, r, 200)
		if r.M()["email"] != email {
			t.Fatalf("tentativa %d com estado inesperado: %s", i, r.Body)
		}
	}
	expect(t, trocar(registrado, senhaE11), 429) // cinco envios na conta
	r := trocar("livre4@nitrous.test", senhaE11)
	expect(t, r, 429) // sétimo pedido, bloqueado antes de chegar ao service
	if !strings.HasPrefix(r.M()["detail"].(string), "Muitas tentativas.") {
		t.Fatalf("esperava limite por IP: %s", r.Body)
	}
}

func TestE11TrocaPropriaSenhaCancelamentoESessoes(t *testing.T) {
	h := setup(t)
	admin, email := empresaE11(h, "Troca própria E11")
	h.app.IAM.ConfigurarConfirmacao(h.app.Mail, h.srv.URL)
	agora := time.Now()
	h.app.IAM.Now = func() time.Time { return agora }
	login := func() resp {
		r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]string{"email": email, "senha": senhaE11})
		expect(t, r, 200)
		return r
	}
	atual, outra := login(), login()
	admin.token = atual.M()["access_token"].(string)
	outro := &client{h: h, token: outra.M()["access_token"].(string)}
	itens := admin.do("GET", "/v1/funcionarios", nil).M()["items"].([]any)
	caminho := "/v1/funcionarios/" + itens[0].(map[string]any)["id"].(string)
	ficha := admin.do("GET", caminho, nil)
	expect(t, ficha, 200)
	novo := "troca.propria@nitrous.test"
	dados := map[string]any{"nome": ficha.M()["nome"], "email": novo, "lojas": ficha.M()["lojas"],
		"acesso": map[string]any{"permitir": true, "grupo_id": ficha.M()["acesso"].(map[string]any)["grupo_id"]}}
	salvar := func() resp { return admin.do("PUT", caminho, dados) }
	senhaRecusada := func() {
		t.Helper()
		r := salvar()
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "body.senha_atual") {
			t.Fatalf("esperava erro na senha atual: %s", r.Body)
		}
	}
	senhaRecusada()
	dados["senha_atual"] = "incorreta"
	senhaRecusada()
	dados["campo_invalido"] = true
	rInvalida := salvar()
	expect(t, rInvalida, 422)
	if strings.Contains(string(rInvalida.Body), "incorreta") {
		t.Fatal("a validação expôs a senha enviada")
	}
	delete(dados, "campo_invalido")
	if len(mensagensPara(h, email)) != 0 || len(mensagensPara(h, novo)) != 0 {
		t.Fatal("troca sem senha válida enviou e-mail")
	}
	dados["senha_atual"] = senhaE11
	expect(t, salvar(), 200)
	lerCancelamento := func() string {
		t.Helper()
		msgs := mensagensPara(h, email)
		m := regexp.MustCompile(`/cancelar-troca-email\?token=([\w.-]+)`).FindStringSubmatch(msgs[len(msgs)-1].Corpo)
		if len(m) != 2 {
			t.Fatal("aviso antigo sem link de cancelamento")
		}
		return m[1]
	}
	cancelar := func(token string) resp {
		return h.anon().do("POST", "/v1/auth/email/cancelar", map[string]string{"token": token})
	}
	token := lerCancelamento()
	codigo, link := mensagemE11(t, h, novo)
	expect(t, h.anon().do("GET", "/v1/auth/email/cancelar?token="+token, nil), 405)
	expect(t, cancelar("f"+token), 409)
	expect(t, cancelar(token), 204)
	expect(t, cancelar(token), 409)
	expect(t, confirmarE11(admin, codigo), 409)
	expect(t, h.anon().do("POST", "/v1/auth/email/link", map[string]string{"token": link}), 409)

	expect(t, salvar(), 200)
	token = lerCancelamento()
	agora = agora.Add(7 * 24 * time.Hour)
	expect(t, cancelar(token), 409)
	agora = agora.Add(-7 * 24 * time.Hour)
	dados["email"] = email
	delete(dados, "senha_atual")
	r := salvar()
	expect(t, r, 200)
	if r.M()["email_pendente"] != nil {
		t.Fatalf("salvar endereço antigo não cancelou a troca: %s", r.Body)
	}
	expect(t, cancelar(token), 409)

	dados["email"], dados["senha_atual"] = novo, senhaE11
	expect(t, salvar(), 200)
	token = lerCancelamento()
	codigo, _ = mensagemE11(t, h, novo)
	expect(t, confirmarE11(admin, codigo), 200)
	expect(t, cancelar(token), 409)
	expect(t, admin.do("GET", "/v1/auth/me", nil), 200)
	expect(t, outro.do("GET", "/v1/auth/me", nil), 401)
	renovar := func(r resp) resp {
		return h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": r.M()["refresh_token"]})
	}
	expect(t, renovar(outra), 401)
	expect(t, renovar(atual), 200)
	msgs := mensagensPara(h, email)
	if msgs[len(msgs)-1].Assunto != "Seu e-mail de acesso foi alterado" {
		t.Fatal("aviso de conclusão não enviado")
	}
}

func TestE11ChaveAPICriadorNaoConfirmado(t *testing.T) {
	h := setup(t)
	c, email := empresaE11(h, "Criador E11")
	chave := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read"}})
	expect(t, chave, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET email_confirmado = false WHERE email = $1`, email); err != nil {
		t.Fatal(err)
	}
	agente := &client{h: h, token: chave.M()["chave"].(string)}
	r := agente.do("POST", "/mcp", nil)
	expect(t, r, 403)
	if r.M()["type"] != "/problemas/email-nao-confirmado" {
		t.Fatalf("problema inválido: %s", r.Body)
	}
}
