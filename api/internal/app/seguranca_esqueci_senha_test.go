package app_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/observ/observtest"
)

// S-05: "esqueci a senha" (link por e-mail, uso único, 1 hora).

const senhaNova = "senha-nova-456"

var reTokenRedefinicao = regexp.MustCompile(`/redefinir-senha\?token=([A-Za-z0-9_-]+)`)

func pedirLink(h *harness, email string) resp {
	return h.anon().do("POST", "/v1/auth/senha/esqueci", map[string]any{"email": email})
}

func redefinir(h *harness, token, senha string) resp {
	return h.anon().do("POST", "/v1/auth/senha/redefinir", map[string]any{"token": token, "senha": senha})
}

// mensagensPara devolve os e-mails enviados a um destinatário (o envio é em segundo plano).
func mensagensPara(h *harness, para string) []mail.Msg {
	var out []mail.Msg
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if strings.EqualFold(m.Para, para) {
			out = append(out, m)
		}
	}
	return out
}

// tokenDoEmail espera o n-ésimo e-mail do destinatário e devolve o token do link.
func tokenDoEmail(t *testing.T, h *harness, para string, n int) string {
	t.Helper()
	var ms []mail.Msg
	dbtest.Esperar(t, func() bool {
		ms = mensagensPara(h, para)
		return len(ms) >= n
	}, 3*time.Second, func() string { return fmt.Sprintf("o e-mail %d para %s não chegou", n, para) })
	m := reTokenRedefinicao.FindStringSubmatch(ms[n-1].Corpo)
	if m == nil {
		t.Fatalf("e-mail sem o link de redefinição: %s", ms[n-1].Corpo)
	}
	return m[1]
}

func pedeELe(t *testing.T, h *harness, email string, n int) string {
	t.Helper()
	expect(t, pedirLink(h, email), 200)
	return tokenDoEmail(t, h, email, n)
}

// A resposta é igual com e sem cadastro (e com acesso desativado): corpo, status e cabeçalhos relevantes. Só quem
// tem cadastro ativo recebe o e-mail.
func TestSenhaEsqueciRespostaIgual(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Esqueci Igual")
	_, inativo := h.empresa("Esqueci Inativo")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = false WHERE lower(email) = lower($1)`, inativo); err != nil {
		t.Fatal(err)
	}

	sem := pedirLink(h, "ninguem@nitrous.test")
	desativado := pedirLink(h, inativo)
	com := pedirLink(h, strings.ToUpper(email)) // outra caixa também acha o cadastro
	for _, r := range []resp{sem, desativado, com} {
		expect(t, r, 200)
	}
	if string(sem.Body) != string(com.Body) || string(sem.Body) != string(desativado.Body) {
		t.Errorf("a resposta revela o cadastro:\n sem=%s\n desativado=%s\n com=%s", sem.Body, desativado.Body, com.Body)
	}
	if sem.Header.Get("Content-Type") != com.Header.Get("Content-Type") {
		t.Error("o tipo de conteúdo difere")
	}
	if !strings.Contains(string(com.Body), "Se o e-mail estiver cadastrado, enviamos um link") {
		t.Errorf("mensagem inesperada: %s", com.Body)
	}

	h.app.IAM.AguardarRecuperacao()
	tokenDoEmail(t, h, email, 1) // o e-mail real chegou; os demais, se fossem sair, já teriam saído
	for _, para := range []string{"ninguem@nitrous.test", inativo} {
		if n := len(mensagensPara(h, para)); n != 0 {
			t.Errorf("%s recebeu %d e-mail(s) de redefinição", para, n)
		}
	}
	// e-mail malformado continua 422 (validação de formato, não de cadastro)
	expect(t, pedirLink(h, "isso-nao-e-email"), 422)
}

// O e-mail leva o link do app com o token; o token não é guardado no banco, só o hash.
func TestSenhaEsqueciEmailEBanco(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.AppURL = "https://app.nitrous.test/" })
	_, email := h.empresa("Esqueci Email")
	token := pedeELe(t, h, email, 1)
	m := mensagensPara(h, email)[0]
	if !strings.Contains(m.Corpo, "https://app.nitrous.test/redefinir-senha?token="+token) || !strings.Contains(m.Corpo, "1 hora") {
		t.Errorf("corpo inesperado: %s", m.Corpo)
	}
	if len(token) < 43 { // 32 bytes em base64url
		t.Errorf("token curto: %d caracteres", len(token))
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM senha_redefinicoes WHERE token_hash = $1`, token).Scan(&n); err != nil || n != 0 {
		t.Errorf("o token foi gravado em claro (n=%d err=%v)", n, err)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM senha_redefinicoes WHERE token_hash = encode(sha256($1::bytea), 'hex')`, token).Scan(&n); err != nil || n != 1 {
		t.Errorf("o hash SHA-256 do token deveria estar gravado (n=%d err=%v)", n, err)
	}
}

// Fluxo completo: a senha muda, a antiga para de valer, o link só vale uma vez e senha fraca não gasta o link.
func TestSenhaRedefinirFluxoEUsoUnico(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Esqueci Fluxo")
	token := pedeELe(t, h, email, 1)

	r := redefinir(h, token, "curta")
	expect(t, r, 422)
	if strings.Contains(string(r.Body), "curta") && !strings.Contains(string(r.Body), "8 caracteres") {
		t.Errorf("422 sem a regra: %s", r.Body)
	}
	expect(t, redefinir(h, token, senhaNova), 204) // a senha fraca não consumiu o link
	expect(t, tentaLogin(h, email, "senha-forte-123"), 401)
	expect(t, tentaLogin(h, email, senhaNova), 200)

	r = redefinir(h, token, "outra-senha-789") // reutilizado
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "expirou ou já foi usado") {
		t.Errorf("mensagem do link usado: %s", r.Body)
	}
	expect(t, tentaLogin(h, email, senhaNova), 200) // a segunda tentativa não trocou nada
	expect(t, redefinir(h, "token-que-nao-existe", senhaNova), 422)
}

// O link vale 1 hora (a hora do servidor é a do service).
func TestSenhaRedefinirExpira(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Esqueci Expira")
	agora := time.Now()
	token := pedeELe(t, h, email, 1)

	h.app.IAM.Now = func() time.Time { return agora.Add(61 * time.Minute) }
	expect(t, redefinir(h, token, senhaNova), 422)
	expect(t, tentaLogin(h, email, "senha-forte-123"), 200) // nada mudou

	h.app.IAM.Now = func() time.Time { return agora.Add(59 * time.Minute) }
	expect(t, redefinir(h, token, senhaNova), 204)
	h.app.IAM.Now = time.Now
	expect(t, tentaLogin(h, email, senhaNova), 200)
}

// Pedir de novo invalida o link anterior; pedidos juntos deixam um só link válido.
func TestSenhaEsqueciPedidoNovoInvalidaOAnterior(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteEsqueciEmail = 50 })
	_, email := h.empresa("Esqueci Novo Pedido")
	primeiro := pedeELe(t, h, email, 1)
	segundo := pedeELe(t, h, email, 2)
	if primeiro == segundo {
		t.Fatal("o segundo pedido repetiu o token")
	}
	expect(t, redefinir(h, primeiro, senhaNova), 422)
	expect(t, tentaLogin(h, email, "senha-forte-123"), 200)
	expect(t, redefinir(h, segundo, senhaNova), 204)

	// concorrência: vários pedidos ao mesmo tempo deixam no máximo um link ativo
	done := make(chan struct{})
	for i := 0; i < 6; i++ {
		go func() { pedirLink(h, email); done <- struct{}{} }()
	}
	for i := 0; i < 6; i++ {
		<-done
	}
	h.app.IAM.AguardarRecuperacao()
	var ativos int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM senha_redefinicoes WHERE usado_em IS NULL AND revogado_em IS NULL`).Scan(&ativos); err != nil {
		t.Fatal(err)
	}
	if ativos != 1 {
		t.Errorf("links ativos depois de pedidos simultâneos: %d (esperava 1)", ativos)
	}
}

// Redefinir derruba as sessões: refresh tokens e conexões OAuth do usuário; outro usuário não é afetado.
func TestSenhaRedefinirDerrubaSessoes(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Esqueci Sessoes")
	_, outro := h.empresa("Esqueci Sessoes Outro")
	ctx := context.Background()

	refresh := func(email string) string {
		r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
		expect(t, r, 200)
		return r.M()["refresh_token"].(string)
	}
	rt1, rt2, rtOutro := refresh(email), refresh(email), refresh(outro)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt1}), 200) // vale agora

	// uma conexão OAuth (MCP) do usuário
	var uid, tid, loja string
	if err := h.db.Sys.QueryRow(ctx, `SELECT u.id::text, u.tenant_id::text, (SELECT id::text FROM lojas WHERE tenant_id = u.tenant_id LIMIT 1) FROM users u WHERE lower(u.email) = lower($1)`, email).Scan(&uid, &tid, &loja); err != nil {
		t.Fatal(err)
	}
	var client string
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO oauth_clients (id, nome, redirect_uris) VALUES (gen_random_uuid(), 'Agente', ARRAY['http://127.0.0.1/cb']) RETURNING id::text`).Scan(&client); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO oauth_concessoes (id, tenant_id, client_id, user_id, loja_id, escopos, resource, app_nome)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, ARRAY['mcp:read'], 'x', 'Agente')`, tid, client, uid, loja); err != nil {
		t.Fatal(err)
	}

	token := pedeELe(t, h, email, 1)
	expect(t, redefinir(h, token, senhaNova), 204)

	for _, rt := range []string{rt1, rt2} {
		expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt}), 401)
	}
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rtOutro}), 200)
	var vivas int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND (revoked_at IS NULL OR revoked_at > now())`, uid).Scan(&vivas); err != nil || vivas != 0 {
		t.Errorf("refresh tokens ainda válidos: %d (%v)", vivas, err)
	}
	var revogada bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM oauth_concessoes WHERE user_id = $1`, uid).Scan(&revogada); err != nil || !revogada {
		t.Errorf("a conexão OAuth deveria estar revogada (%v)", err)
	}
}

// Auditoria do pedido e da troca, em nome do próprio usuário, sem segredo.
func TestSenhaRedefinirAuditoria(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Esqueci Auditoria")
	token := pedeELe(t, h, email, 1)
	expect(t, redefinir(h, token, senhaNova), 204)

	rows, err := h.db.Sys.Query(context.Background(), `SELECT a.acao, a.ator_tipo, a.ator_nome, coalesce(a.dados::text,'')
		FROM audit_log a JOIN users u ON u.id = a.entidade_id WHERE a.entidade = 'usuario' AND lower(u.email) = lower($1) ORDER BY a.created_at`, email)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var acoes []string
	for rows.Next() {
		var acao, tipo, nome, dados string
		if err := rows.Scan(&acao, &tipo, &nome, &dados); err != nil {
			t.Fatal(err)
		}
		if tipo != "usuario" || nome == "" {
			t.Errorf("%s: ator %q/%q", acao, tipo, nome)
		}
		if strings.Contains(dados, token) || strings.Contains(dados, senhaNova) {
			t.Errorf("%s: a auditoria guardou segredo: %s", acao, dados)
		}
		acoes = append(acoes, acao)
	}
	if got := strings.Join(acoes, ","); got != "senha_redefinicao_solicitada,senha_redefinida" {
		t.Errorf("eventos de auditoria: %s", got)
	}
}

// Limite por e-mail: conta também e-mails que não existem; outro e-mail não é atingido.
func TestSenhaEsqueciLimitePorEmail(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteEsqueciEmail = 2 })
	_, email := h.empresa("Esqueci Limite Email")
	_, outro := h.empresa("Esqueci Limite Outro")
	for i := 0; i < 2; i++ {
		expect(t, pedirLink(h, email), 200)
	}
	r := pedirLink(h, strings.ToUpper(email))
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" || !strings.Contains(r.Header.Get("Content-Type"), "problem+json") {
		t.Errorf("429 sem Retry-After ou fora do RFC 9457: %v", r.Header)
	}
	expect(t, pedirLink(h, outro), 200)
	for i := 0; i < 2; i++ {
		expect(t, pedirLink(h, "ninguem@nitrous.test"), 200)
	}
	expect(t, pedirLink(h, "ninguem@nitrous.test"), 429) // não revela quais e-mails existem
	h.app.IAM.AguardarRecuperacao()
	if n := len(mensagensPara(h, email)); n > 2 {
		t.Errorf("o limite não impediu o envio: %d e-mails", n)
	}
}

// Limite por IP: cada rota tem o seu contador, e o X-Forwarded-For só vale com proxy confiável.
func TestSenhaLimitePorIP(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteIPPorMin = 3 })
	for i := 0; i < 3; i++ {
		expect(t, pedirLink(h, "ninguem"+string(rune('a'+i))+"@nitrous.test"), 200)
	}
	r := pedirLink(h, "outro@nitrous.test")
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Error("429 sem Retry-After")
	}
	for i := 0; i < 3; i++ {
		expect(t, redefinir(h, "token-invalido", senhaNova), 422)
	}
	expect(t, redefinir(h, "token-invalido", senhaNova), 429)
	expect(t, tentaLogin(h, "x@nitrous.test", "qualquer-123"), 401) // o login tem contador próprio

	h2 := setupCfg(t, func(c *config.Config) { c.LimiteIPPorMin = 1; c.TrustedProxies = "127.0.0.0/8" })
	for _, ip := range []string{"198.51.100.1", "198.51.100.2"} {
		expect(t, requisicaoJSON(t, h2, "POST", "/v1/auth/senha/esqueci", `{"email":"z@nitrous.test"}`, map[string]string{"X-Forwarded-For": ip}), 200)
	}
	expect(t, requisicaoJSON(t, h2, "POST", "/v1/auth/senha/esqueci", `{"email":"z@nitrous.test"}`, map[string]string{"X-Forwarded-For": "198.51.100.1"}), 429)
}

// Quem ficou bloqueado por tentativas de login volta a poder entrar depois de redefinir a senha.
func TestSenhaRedefinirLiberaOLoginBloqueado(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteLoginEmail = 2 })
	_, email := h.empresa("Esqueci Bloqueado")
	expect(t, tentaLogin(h, email, "errada-1234"), 401)
	expect(t, tentaLogin(h, email, "errada-1234"), 401)
	expect(t, tentaLogin(h, email, senhaNova), 429)
	token := pedeELe(t, h, email, 1)
	expect(t, redefinir(h, token, senhaNova), 204)
	expect(t, tentaLogin(h, email, senhaNova), 200)
}

// Usuário desativado depois do pedido não redefine (e o link não é gasto); reativado, o link ainda vale.
func TestSenhaRedefinirUsuarioDesativado(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Esqueci Desativado")
	token := pedeELe(t, h, email, 1)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = false WHERE lower(email) = lower($1)`, email); err != nil {
		t.Fatal(err)
	}
	expect(t, redefinir(h, token, senhaNova), 401)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = true WHERE lower(email) = lower($1)`, email); err != nil {
		t.Fatal(err)
	}
	expect(t, tentaLogin(h, email, "senha-forte-123"), 200) // nada mudou
	expect(t, redefinir(h, token, senhaNova), 204)
}

// O 422 da redefinição não devolve a senha nem o token que vieram no corpo.
func TestSenhaRedefinirNaoEcoaSegredos(t *testing.T) {
	h := setup(t)
	for _, body := range []string{`{"token":"tok-secreto-1","senha":"curta"}`, `{"token":"tok-secreto-1"}`, `{"senha":"minha-senha-secreta-1"}`} {
		r := requisicaoJSON(t, h, "POST", "/v1/auth/senha/redefinir", body, nil)
		expect(t, r, 422)
		if strings.Contains(string(r.Body), "tok-secreto-1") || strings.Contains(string(r.Body), "minha-senha-secreta-1") || strings.Contains(string(r.Body), "curta") {
			t.Errorf("o 422 ecoou segredo (%s): %s", body, r.Body)
		}
	}
}

// A tabela segue o padrão: RLS por empresa e FK composta (tenant_id, user_id).
func TestIsolamentoSenhaRedefinicoes(t *testing.T) {
	h := setup(t)
	_, emailA := h.empresa("Esqueci Iso A")
	_, emailB := h.empresa("Esqueci Iso B")
	pedeELe(t, h, emailA, 1)
	pedeELe(t, h, emailB, 1)
	ctx := context.Background()

	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM senha_redefinicoes`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou: o papel da aplicação sem tenant viu %d linhas (%v)", n, err)
	}
	var tenantA, tenantB, userB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Esqueci Iso A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Esqueci Iso B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE tenant_id = $1`, tenantB).Scan(&userB)

	tx, err := h.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantA); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM senha_redefinicoes WHERE tenant_id <> $1::uuid`, tenantA).Scan(&n); err != nil || n != 0 {
		t.Errorf("a empresa A viu %d link(s) da B (%v)", n, err)
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM senha_redefinicoes`).Scan(&n); err != nil || n != 1 {
		t.Errorf("a empresa A deveria ver 1 link, viu %d (%v)", n, err)
	}
	// no banco: um link da A não pode apontar para usuário da B
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO senha_redefinicoes (id, tenant_id, user_id, token_hash, expires_at, usado_em) VALUES (gen_random_uuid(), $1, $2, 'x', now(), now())`, tenantA, userB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
}

// Redefinir a senha junto com a renovação da sessão não trava nem dá erro 500 (mesma ordem de travas do
// pedido de link, da troca de senha e do refresh); o refresh que perde a corrida responde 401.
func TestSenhaRedefinirComRefreshConcorrente(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteEsqueciEmail = 50 })
	_, email := h.empresa("Esqueci Corrida")
	atual := "senha-forte-123"
	for rodada := 1; rodada <= 8; rodada++ {
		r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": atual})
		expect(t, r, 200)
		rt := r.M()["refresh_token"].(string)
		token := pedeELe(t, h, email, rodada)
		nova := fmt.Sprintf("senha-rodada-%d-xyz", rodada)
		status := make(chan int, 4)
		go func() { status <- redefinir(h, token, nova).Status }()
		for i := 0; i < 3; i++ {
			go func() {
				status <- h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt}).Status
			}()
		}
		var redef int
		for i := 0; i < 4; i++ {
			if st := <-status; st != 200 && st != 401 && st != 204 {
				t.Fatalf("rodada %d: status inesperado %d", rodada, st)
			} else if st == 204 {
				redef = st
			}
		}
		if redef != 204 {
			t.Fatalf("rodada %d: a redefinição deveria dar 204", rodada)
		}
		atual = nova
		expect(t, tentaLogin(h, email, atual), 200)
	}
}

// Excluir o funcionário (o usuário é desativado) revoga o link pedido antes.
func TestSenhaExcluirFuncionarioRevogaLink(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Esqueci Exclui")
	_, loja := usuarioNoGrupo(t, h, admin, "Operador", []string{"cadastros.clientes.ver"})
	_ = loja
	var email, fid string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.email, f.id::text FROM users u JOIN funcionarios f ON f.user_id = u.id WHERE u.email LIKE 'operador%'`).Scan(&email, &fid); err != nil {
		t.Fatal(err)
	}
	token := pedeELe(t, h, email, 1)
	expect(t, admin.do("DELETE", "/v1/funcionarios/"+fid, nil), 204)
	var ativos int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM senha_redefinicoes WHERE usado_em IS NULL AND revogado_em IS NULL`).Scan(&ativos); err != nil || ativos != 0 {
		t.Errorf("links ativos depois da exclusão: %d (%v)", ativos, err)
	}
	expect(t, redefinir(h, token, senhaNova), 422)
}

// Trocar a própria senha (S-03) revoga o link de "esqueci a senha" pedido antes.
func TestSenhaMinhaSenhaRevogaLink(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Esqueci Minha Senha")
	token := pedeELe(t, h, email, 1)
	s := entrar(t, h, email, "senha-forte-123")
	expect(t, s.trocar("senha-forte-123", "outra-senha-456"), 204)

	r := redefinir(h, token, senhaNova)
	if r.Status < 400 || r.Status >= 500 {
		t.Fatalf("o link antigo deveria dar 4xx, deu %d: %s", r.Status, r.Body)
	}
	expect(t, tentaLogin(h, email, "outra-senha-456"), 200) // a senha da troca segue valendo
	var ativos int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM senha_redefinicoes WHERE usado_em IS NULL AND revogado_em IS NULL`).Scan(&ativos); err != nil || ativos != 0 {
		t.Errorf("links ativos depois da troca: %d (%v)", ativos, err)
	}
}

// ROB-07: a falha do envio em segundo plano chega ao Sentry (1 evento) com a empresa do pedido, porque o prazo nasce do contexto
// do pedido (context.WithoutCancel) e não de context.Background().
func TestEsqueciSenhaFalhaDeFundoChegaAoSentry(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Esqueci Sentry")
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM users WHERE lower(email) = lower($1)`, email).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	// uma rodada morta no meio pode ter deixado a tabela renomeada neste banco: desfaz antes (o erro de «não existe» é o normal)
	_, _ = h.db.Sys.Exec(context.Background(), `ALTER TABLE IF EXISTS senha_redefinicoes_rob07 RENAME TO senha_redefinicoes`)
	// a tabela some por um instante: criarLinkSenha falha com um erro de banco
	if _, err := h.db.Sys.Exec(context.Background(), `ALTER TABLE senha_redefinicoes RENAME TO senha_redefinicoes_rob07`); err != nil {
		t.Fatal(err)
	}
	restaurada := false
	restaurar := func() {
		if !restaurada {
			restaurada = true
			if _, err := h.db.Sys.Exec(context.Background(), `ALTER TABLE senha_redefinicoes_rob07 RENAME TO senha_redefinicoes`); err != nil {
				t.Error(err)
			}
		}
	}
	defer restaurar()

	o, eventos := observtest.Abrir(t)
	ctx := o.Contexto(authctx.With(context.Background(), authctx.Principal{TenantID: tid}))
	if _, err := h.app.IAM.EsqueciSenha(ctx, iam.EsqueciSenhaInput{Email: email}); err != nil {
		t.Fatal(err)
	}
	h.app.IAM.AguardarRecuperacao()
	restaurar()

	ev := eventos.Eventos()
	if len(ev) != 1 {
		t.Fatalf("esperava 1 evento no Sentry, vieram %d", len(ev))
	}
	if ev[0].Tags["tenant_id"] != tid.String() {
		t.Fatalf("evento sem o tenant_id do pedido: %v", ev[0].Tags)
	}
}
