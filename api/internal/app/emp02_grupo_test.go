package app_test

import (
	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/db/dbtest"
	"strconv"
	"time"

	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"nitrous/api/internal/platform/mail"
	"strings"
	"testing"
)

// EMP-02: grupo econômico. Uma pessoa, um usuário por empresa, troca de empresa sem novo login e sem furar o RLS.

func grupoEntrar(t *testing.T, h *harness, email string) (c *client, refresh string) {
	t.Helper()
	r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, r, 200)
	return &client{h: h, token: r.M()["access_token"].(string)}, r.M()["refresh_token"].(string)
}

func grupoTrocar(t *testing.T, h *harness, c *client, tenant string) (*client, string, resp) {
	t.Helper()
	r := c.do("POST", "/v1/auth/trocar-empresa?modo=token", map[string]any{"tenant_id": tenant})
	if r.Status != 200 {
		return nil, "", r
	}
	return &client{h: h, token: r.M()["access_token"].(string)}, r.M()["refresh_token"].(string), r
}

func grupoLojas(t *testing.T, c *client) []string {
	t.Helper()
	var nomes []string
	for _, l := range lista(t, c, "/v1/lojas") {
		nomes = append(nomes, l["nome"].(string))
	}
	return nomes
}

func grupoGrupoAcesso(t *testing.T, c *client, nome string) string {
	t.Helper()
	for _, g := range lista(t, c, "/v1/grupos-acesso") {
		if g["nome"] == nome {
			return g["id"].(string)
		}
	}
	t.Fatalf("grupo de acesso %q não existe", nome)
	return ""
}

func grupoTemNome(nomes []string, nome string) bool {
	for _, n := range nomes {
		if n == nome {
			return true
		}
	}
	return false
}

// Criar outra empresa por dentro, trocar de ida e volta: o RLS segue valendo, o token da origem morre e a pessoa não vê a outra empresa.
func TestGrupoEconomicoTrocaIsolaPorRLSEInvalidaOrigem(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Grupo Alfa")
	a, rtA := grupoEntrar(t, h, email)
	expect(t, a.do("POST", "/v1/lojas", map[string]any{"nome": "Loja So Da Alfa"}), 201)

	r := a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Grupo Beta"})
	expect(t, r, 201)
	tenB := r.M()["tenant_id"].(string)
	tenA := tenantDe(t, h, email).String()

	var empresas struct {
		Empresas []map[string]any `json:"empresas"`
	}
	g := a.do("GET", "/v1/auth/empresas", nil)
	expect(t, g, 200)
	g.JSON(&empresas)
	if len(empresas.Empresas) != 2 {
		t.Fatalf("esperava 2 empresas no grupo, veio %s", g.Body)
	}
	if me := a.do("GET", "/v1/auth/me", nil); me.M()["empresas_grupo"].(float64) != 2 {
		t.Fatalf("/auth/me sem empresas_grupo=2: %s", me.Body)
	}

	b, _, _ := grupoTrocar(t, h, a, tenB)
	if b == nil {
		t.Fatal("troca para a empresa B falhou")
	}
	// token e refresh da origem não valem mais
	expect(t, a.do("GET", "/v1/auth/me", nil), 401)
	expect(t, h.anon().do("POST", "/v1/auth/refresh", map[string]any{"refresh_token": rtA}), 401)
	// dentro da B só existe a B
	nomes := grupoLojas(t, b)
	if grupoTemNome(nomes, "Loja So Da Alfa") || len(nomes) != 1 {
		t.Fatalf("a empresa B enxerga dados da A: %v", nomes)
	}
	meB := b.do("GET", "/v1/auth/me", nil)
	expect(t, meB, 200)
	if meB.M()["empresa"] != "Grupo Beta" {
		t.Fatalf("empresa da sessão B: %s", meB.Body)
	}
	expect(t, b.do("POST", "/v1/lojas", map[string]any{"nome": "Loja So Da Beta"}), 201)

	// volta para a A: vê a A e não a B
	a2, _, _ := grupoTrocar(t, h, b, tenA)
	if a2 == nil {
		t.Fatal("volta para a empresa A falhou")
	}
	expect(t, b.do("GET", "/v1/auth/me", nil), 401)
	nomes = grupoLojas(t, a2)
	if !grupoTemNome(nomes, "Loja So Da Alfa") || grupoTemNome(nomes, "Loja So Da Beta") {
		t.Fatalf("depois de voltar, a A mostra %v", nomes)
	}
	// mesma empresa: recusado; empresa fora do grupo: recusada
	expect(t, a2.do("POST", "/v1/auth/trocar-empresa", map[string]any{"tenant_id": tenA}), 409)
	_, outra := h.empresa("Fora Do Grupo")
	expect(t, a2.do("POST", "/v1/auth/trocar-empresa", map[string]any{"tenant_id": tenantDe(t, h, outra).String()}), 403)
	// auditoria dos dois lados
	var saida, entrada int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE acao='troca_empresa_saida' AND tenant_id=$1), count(*) FILTER (WHERE acao='troca_empresa_entrada' AND tenant_id=$2) FROM audit_log`, tenA, tenB).Scan(&saida, &entrada)
	if saida < 1 || entrada < 1 {
		t.Fatalf("auditoria da troca: saida=%d entrada=%d", saida, entrada)
	}
}

// O membro técnico não entra por senha nem pelo e-mail técnico; o e-mail de login segue único no sistema.
func TestGrupoEconomicoMembroNaoEntraEEmailSegueUnico(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Grupo Gama")
	a, _ := grupoEntrar(t, h, email)
	r := a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Grupo Delta"})
	expect(t, r, 201)
	tenB := r.M()["tenant_id"].(string)
	var membro, hash string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT email, senha_hash FROM users WHERE tenant_id = $1`, tenB).Scan(&membro, &hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(membro, ".invalid") || hash != "!" {
		t.Fatalf("membro técnico malformado: %q %q", membro, hash)
	}
	for _, senha := range []string{"senha-forte-123", "!", ""} {
		if st := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": membro, "senha": senha}).Status; st != 401 && st != 422 {
			t.Fatalf("o membro técnico entrou por senha %q (%d)", senha, st)
		}
	}
	// e-mail já cadastrado continua recusado no cadastro
	dup := h.anon().do("POST", "/v1/auth/cadastro", map[string]any{"empresa": "Outra", "nome": "Quem", "email": strings.ToUpper(email), "senha": "senha-forte-123"})
	if dup.Status != 422 {
		t.Fatalf("e-mail duplicado deveria ser recusado: %d %s", dup.Status, dup.Body)
	}
}

// Convite entre duas empresas (admin de ambas), troca nos dois sentidos, revogação que barra a troca e revogação que não vale sobre a origem.
func TestGrupoEconomicoConviteERevogacao(t *testing.T) {
	h := setup(t)
	_, emailA := h.empresa("Conv Alfa")
	_, emailC := h.empresa("Conv Charlie")
	a, _ := grupoEntrar(t, h, emailA)
	c, _ := grupoEntrar(t, h, emailC)
	tenA, tenC := tenantDe(t, h, emailA).String(), tenantDe(t, h, emailC).String()

	// código errado e aceite sem permissão de administrador
	expect(t, c.do("POST", "/v1/grupo-economico/convites/aceitar", map[string]any{"codigo": "ngc_inexistente0000", "grupo_acesso_id": grupoGrupoAcesso(t, c, "Vendedor")}), 422)
	r := a.do("POST", "/v1/grupo-economico/convites", map[string]any{"grupo_acesso_id": grupoGrupoAcesso(t, a, "Vendedor")})
	expect(t, r, 201)
	codigo := r.M()["codigo"].(string)
	// a própria empresa não aceita o próprio convite
	expect(t, a.do("POST", "/v1/grupo-economico/convites/aceitar", map[string]any{"codigo": codigo, "grupo_acesso_id": grupoGrupoAcesso(t, a, "Vendedor")}), 409)
	expect(t, c.do("POST", "/v1/grupo-economico/convites/aceitar", map[string]any{"codigo": codigo, "grupo_acesso_id": grupoGrupoAcesso(t, c, "Vendedor")}), 200)
	// uso único
	expect(t, c.do("POST", "/v1/grupo-economico/convites/aceitar", map[string]any{"codigo": codigo, "grupo_acesso_id": grupoGrupoAcesso(t, c, "Vendedor")}), 422)

	// o administrador da A entra na C como Vendedor (grupo escolhido pela C): permissões por empresa, nada herdado
	aNaC, _, resp := grupoTrocar(t, h, a, tenC)
	if aNaC == nil {
		t.Fatalf("troca A para C falhou: %s", resp.Body)
	}
	if aNaC.do("GET", "/v1/grupo-economico", nil).Status != 403 || aNaC.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Escalada"}).Status != 403 {
		t.Fatal("o Vendedor da C não pode gerir o grupo nem criar empresa")
	}
	me := aNaC.do("GET", "/v1/auth/me", nil)
	expect(t, me, 200)
	if me.M()["empresa"] != "Conv Charlie" {
		t.Fatalf("empresa: %s", me.Body)
	}
	// e o administrador da C entra na A
	cNaA, _, resp := grupoTrocar(t, h, c, tenA)
	if cNaA == nil {
		t.Fatalf("troca C para A falhou: %s", resp.Body)
	}
	// a C revoga o acesso da pessoa da A: a sessão dela na C cai e a troca é barrada
	cAdm, _ := grupoEntrar(t, h, emailC)
	var visao struct {
		Vinculos []map[string]any `json:"vinculos"`
	}
	v := cAdm.do("GET", "/v1/grupo-economico", nil)
	expect(t, v, 200)
	v.JSON(&visao)
	var idMembro, idOrigem string
	for _, x := range visao.Vinculos {
		if x["membro"] == true {
			idMembro = x["id"].(string)
		} else {
			idOrigem = x["id"].(string)
		}
	}
	if idMembro == "" || idOrigem == "" {
		t.Fatalf("vínculos da C: %s", v.Body)
	}
	expect(t, cAdm.do("POST", "/v1/grupo-economico/vinculos/"+idOrigem+"/revogar", nil), 409)
	expect(t, cAdm.do("POST", "/v1/grupo-economico/vinculos/"+idMembro+"/revogar", nil), 204)
	expect(t, aNaC.do("GET", "/v1/auth/me", nil), 401)
	a3, _ := grupoEntrar(t, h, emailA)
	if _, _, r := grupoTrocar(t, h, a3, tenC); r.Status != 403 {
		t.Fatalf("vínculo revogado deveria barrar a troca: %d %s", r.Status, r.Body)
	}
	// o sentido contrário segue funcionando
	c4, _ := grupoEntrar(t, h, emailC)
	if x, _, r := grupoTrocar(t, h, c4, tenA); x == nil {
		t.Fatalf("C para A deveria seguir valendo: %s", r.Body)
	}
}

// As tabelas do grupo são da plataforma: o papel da aplicação não as toca, o nitrous_sys só tem o mínimo.
func TestIsolamentoGrupoEconomicoSoPeloSys(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	for _, tabela := range []string{"grupos_economicos", "grupo_vinculos", "grupo_convites"} {
		var le, escreve bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_table_privilege('nitrous_app', $1, 'SELECT'), has_table_privilege('nitrous_app', $1, 'INSERT')`, tabela).Scan(&le, &escreve); err != nil {
			t.Fatal(err)
		}
		if le || escreve {
			t.Errorf("nitrous_app não pode tocar %s (select=%v insert=%v)", tabela, le, escreve)
		}
		var rls, forca bool
		h.db.Sys.QueryRow(ctx, `SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE relname = $1`, tabela).Scan(&rls, &forca)
		if !rls || !forca {
			t.Errorf("%s sem RLS forçado", tabela)
		}
		var del bool
		h.db.Sys.QueryRow(ctx, `SELECT has_table_privilege('nitrous_sys', $1, 'DELETE')`, tabela).Scan(&del)
		if del {
			t.Errorf("nitrous_sys não deveria apagar %s", tabela)
		}
	}
	// pelo pool da aplicação, mesmo dentro de uma empresa, a leitura é negada
	_, outra := h.empresa("Iso Grupo")
	txEmpresa(t, h, tenantDe(t, h, outra), false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT count(*) FROM grupo_vinculos`); err == nil {
			t.Error("a aplicação leu grupo_vinculos")
		}
		return nil
	})
	var le bool
	h.db.Sys.QueryRow(ctx, `SELECT has_function_privilege('nitrous_app', 'app_grupo_empresas(uuid)', 'EXECUTE')`).Scan(&le)
	if le {
		t.Error("nitrous_app não executa app_grupo_empresas")
	}
}

// pessoaComMembro cria a empresa de origem e outra empresa no grupo, e deixa a pessoa numa sessão de membro na segunda.
func grupoPessoaComMembro(t *testing.T, h *harness, nome string) (email string, membro *client, refreshMembro string, tenB string) {
	t.Helper()
	_, email = h.empresa(nome)
	a, _ := grupoEntrar(t, h, email)
	r := a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": nome + " B"})
	expect(t, r, 201)
	tenB = r.M()["tenant_id"].(string)
	membro, refreshMembro, resp := grupoTrocar(t, h, a, tenB)
	if membro == nil {
		t.Fatalf("troca para o membro: %s", resp.Body)
	}
	return
}

func grupoMembroCaiu(t *testing.T, h *harness, membro *client, refresh, motivo string) {
	t.Helper()
	if st := membro.do("GET", "/v1/auth/me", nil).Status; st != 401 {
		t.Fatalf("%s: o access token do membro ainda vale (%d)", motivo, st)
	}
	if st := h.anon().do("POST", "/v1/auth/refresh", map[string]any{"refresh_token": refresh}).Status; st != 401 {
		t.Fatalf("%s: o refresh do membro ainda vale (%d)", motivo, st)
	}
}

// M1: as sessões dos membros não sobrevivem à perda da conta de origem (troca de senha, redefinição e desativação).
func TestGrupoEconomicoMembroCaiComAContaDeOrigem(t *testing.T) {
	h := setup(t)
	// troca de senha
	email, m, rt, _ := grupoPessoaComMembro(t, h, "Origem Senha")
	a, rtA := grupoEntrar(t, h, email)
	expect(t, m.do("GET", "/v1/auth/me", nil), 200)
	expect(t, a.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "outra-senha-456", "refresh_token": rtA}), 204)
	grupoMembroCaiu(t, h, m, rt, "troca de senha")

	// redefinição pelo link
	email, m, rt, _ = grupoPessoaComMembro(t, h, "Origem Reset")
	expect(t, pedirLink(h, email), 200)
	var token string
	dbtest.Esperar(t, func() bool {
		for _, msg := range mensagensPara(h, email) {
			if x := reTokenRedefinicao.FindStringSubmatch(msg.Corpo); x != nil {
				token = x[1]
			}
		}
		return token != ""
	}, 5*time.Second, func() string { return "sem link de redefinição" }, 100*time.Millisecond)
	expect(t, redefinir(h, token, senhaNova), 204)
	grupoMembroCaiu(t, h, m, rt, "redefinição")

	// desativação da conta de origem por outro administrador
	admin, adminEmail := h.empresa("Origem Desativa")
	x, _ := usuarioComPerms(t, h, admin, "Pessoa X", "x.grupo@nitrous.test", []string{"*"})
	r := x.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Origem Desativa B"})
	expect(t, r, 201)
	mx, rtx, resp := grupoTrocar(t, h, x, r.M()["tenant_id"].(string))
	if mx == nil {
		t.Fatalf("troca de X: %s", resp.Body)
	}
	expect(t, mx.do("GET", "/v1/auth/me", nil), 200)
	var funcs struct {
		Items []map[string]any `json:"items"`
	}
	admin.do("GET", "/v1/funcionarios?q=Pessoa+X", nil).JSON(&funcs)
	if len(funcs.Items) != 1 {
		t.Fatalf("funcionário X: %v", funcs.Items)
	}
	if st := admin.do("DELETE", "/v1/funcionarios/"+funcs.Items[0]["id"].(string), nil).Status; st != 200 && st != 204 {
		t.Fatalf("excluir X: %d", st)
	}
	grupoMembroCaiu(t, h, mx, rtx, "desativação")
	_ = adminEmail
}

// M2: nada sai para o e-mail técnico do membro (domínio .invalid), nem o link de senha.
func TestGrupoEconomicoNaoEnviaParaEmailTecnico(t *testing.T) {
	if !mail.Invalido("membro-x@membro.nitrous.invalid") || !mail.Invalido("Fulano <a@b.INVALID>") || mail.Invalido("a@nitrous.test") || mail.Invalido("a@invalid.com") {
		t.Fatal("mail.Invalido classificou errado")
	}
	mem := &mail.Memoria{}
	_ = mem.Enviar(context.Background(), mail.Msg{Para: "membro-x@membro.nitrous.invalid", Assunto: "x"})
	if len(mem.Todas()) != 0 {
		t.Fatal("a memória guardou e-mail para .invalid")
	}
	h := setup(t)
	_, email := h.empresa("Mail Membro")
	a, _ := grupoEntrar(t, h, email)
	r := a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Mail Membro B"})
	expect(t, r, 201)
	var tecnico string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT email FROM users WHERE tenant_id = $1`, r.M()["tenant_id"]).Scan(&tecnico); err != nil {
		t.Fatal(err)
	}
	if st := pedirLink(h, tecnico).Status; st != 200 {
		t.Fatalf("esqueci a senha do técnico: %d", st)
	}
	time.Sleep(500 * time.Millisecond) // espera:ok prova de ausência: o e-mail técnico nunca sai e o envio em segundo plano não deixa marca de fim para esperar
	if n := len(mensagensPara(h, tecnico)); n != 0 {
		t.Fatalf("o link de senha foi enviado ao e-mail técnico (%d)", n)
	}
}

// M3: o 2FA é da pessoa. Do membro em B para C (que exige 2FA) vale o 2FA da conta de origem.
func TestGrupoEconomicoSaltoEntreMembrosComDuasEtapas(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Salto 2FA")
	a, _ := grupoEntrar(t, h, email)
	rb := a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Salto 2FA B"})
	expect(t, rb, 201)
	rc := a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Salto 2FA C"})
	expect(t, rc, 201)
	tenB, tenC := rb.M()["tenant_id"].(string), rc.M()["tenant_id"].(string)
	ligarDuasEtapas(t, h, a)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE grupos_acesso SET exige_2fa = true WHERE tenant_id = $1`, tenC); err != nil {
		t.Fatal(err)
	}
	mb, _, resp := grupoTrocar(t, h, a, tenB)
	if mb == nil {
		t.Fatalf("A para B: %s", resp.Body)
	}
	mc, _, resp := grupoTrocar(t, h, mb, tenC)
	if mc == nil {
		t.Fatalf("B para C (exige 2FA, origem com 2FA ligado): %s", resp.Body)
	}
	// sem 2FA na origem, o destino que exige continua recusando
	_, email2 := h.empresa("Salto Sem 2FA")
	a2, _ := grupoEntrar(t, h, email2)
	r2 := a2.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Salto Sem 2FA B"})
	expect(t, r2, 201)
	h.db.Sys.Exec(context.Background(), `UPDATE grupos_acesso SET exige_2fa = true WHERE tenant_id = $1`, r2.M()["tenant_id"])
	if _, _, r := grupoTrocar(t, h, a2, r2.M()["tenant_id"].(string)); r.Status != 403 {
		t.Fatalf("sem 2FA na origem deveria recusar: %d", r.Status)
	}
}

// L1/L2: o aceite de convite tem limite de tentativas por pessoa, e o teto de empresas do grupo vale.
func TestGrupoEconomicoLimiteDoAceiteETeto(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Limite Convite")
	a, _ := grupoEntrar(t, h, email)
	gid := grupoGrupoAcesso(t, a, "Vendedor")
	var ultimo int
	for i := 0; i < 12; i++ {
		ultimo = a.do("POST", "/v1/grupo-economico/convites/aceitar", map[string]any{"codigo": "ngc_chute_errado_" + strconv.Itoa(i), "grupo_acesso_id": gid}).Status
	}
	if ultimo != 429 {
		t.Fatalf("esperava 429 depois de muitos chutes, veio %d", ultimo)
	}
	_, email2 := h.empresa("Teto Grupo")
	b, _ := grupoEntrar(t, h, email2)
	for i := 1; i < 10; i++ {
		expect(t, b.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Teto Grupo " + strconv.Itoa(i)}), 201)
	}
	expect(t, b.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Teto Grupo 11"}), 409)
}

// M1 (revisão): o admin redefine o 2FA da conta de origem e o horário encerra as sessões dela; o membro cai junto nos dois casos.
func TestGrupoEconomicoMembroCaiComReset2FAEForaDoHorario(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, _ := h.empresa("Origem Reset2FA")
	for i, caso := range []string{"reset2fa", "horario"} {
		email := "x." + caso + "@nitrous.test"
		x, _ := usuarioComPerms(t, h, admin, "Pessoa "+caso, email, []string{"*"})
		r := x.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Origem " + caso + " B"})
		expect(t, r, 201)
		if caso == "reset2fa" {
			ligarDuasEtapas(t, h, x)
		}
		mx, rtx, resp := grupoTrocar(t, h, x, r.M()["tenant_id"].(string))
		if mx == nil {
			t.Fatalf("%s: troca de X: %s", caso, resp.Body)
		}
		expect(t, mx.do("GET", "/v1/auth/me", nil), 200)
		switch caso {
		case "reset2fa":
			var uid string
			if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, email).Scan(&uid); err != nil {
				t.Fatal(err)
			}
			expect(t, admin.do("POST", "/v1/usuarios/"+uid+"/2fa/redefinir", nil), 204)
		case "horario":
			if _, err := h.db.Sys.Exec(ctx, `UPDATE funcionarios SET encerrar_fora_horario = true, horario_grade = $2 WHERE email = $1`, email, strings.Repeat("0", iam.GradeTotal)); err != nil {
				t.Fatal(err)
			}
			if _, err := h.app.IAM.EncerrarForaDoHorario(ctx); err != nil {
				t.Fatal(err)
			}
		}
		grupoMembroCaiu(t, h, mx, rtx, caso)
		_ = i
	}
}

// EMP-02b: duas criações disputam o último lugar do grupo. A perdedora recebe o erro do teto e não sobra empresa nem usuário-membro
// (o teto e o vínculo moram na transação do cadastro). A barreira é a trava do grupo, segurada pelo teste até as duas esperarem.
func TestGrupoEconomicoCorridaNoUltimoLugarNaoDeixaEmpresaOrfa(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Corrida Teto")
	a, _ := grupoEntrar(t, h, email)
	for i := 1; i < 9; i++ { // 1 de origem + 8 = 9 empresas: sobra um lugar
		expect(t, a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Corrida Teto " + strconv.Itoa(i)}), 201)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var grupo string
	if err := h.db.Sys.QueryRow(ctx, `SELECT v.grupo_id::text FROM grupo_vinculos v JOIN users u ON u.id = v.user_id WHERE lower(u.email) = lower($1)`, email).Scan(&grupo); err != nil {
		t.Fatal(err)
	}
	contar := func() (tenants, membros int) {
		if err := h.db.Sys.QueryRow(ctx, `SELECT (SELECT count(*) FROM tenants), (SELECT count(*) FROM users WHERE email LIKE 'membro-%@membro.nitrous.invalid')`).Scan(&tenants, &membros); err != nil {
			t.Fatal(err)
		}
		return
	}
	tenantsAntes, membrosAntes := contar()

	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var pid int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid() FROM grupos_economicos WHERE id = $1 FOR UPDATE`, grupo).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	respostas := make(chan resp, 2)
	for i := range 2 {
		go func() {
			respostas <- a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Corrida Disputa " + strconv.Itoa(i)})
		}()
	}
	esperarBloqueados(t, h, ctx, pid, 2)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	status := map[int]int{}
	for range 2 {
		status[respostaConcorrente(t, ctx, respostas).Status]++
	}
	if status[201] != 1 || status[409] != 1 {
		t.Fatalf("uma criação deve passar e a outra bater no teto: %v", status)
	}
	tenantsDepois, membrosDepois := contar()
	if tenantsDepois != tenantsAntes+1 || membrosDepois != membrosAntes+1 {
		t.Fatalf("a perdedora deixou resto: empresas %d -> %d, membros %d -> %d", tenantsAntes, tenantsDepois, membrosAntes, membrosDepois)
	}
	var vinculos int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(DISTINCT empresa_id) FROM grupo_vinculos WHERE grupo_id = $1 AND ativo`, grupo).Scan(&vinculos); err != nil {
		t.Fatal(err)
	}
	if vinculos != 10 {
		t.Fatalf("o grupo deve fechar no teto (10), tem %d", vinculos)
	}
	// auditoria das duas pontas da empresa que passou (a origem registra «empresa_criada», a nova «empresa_criada_no_grupo»)
	var porAcao int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(DISTINCT acao) FROM audit_log WHERE acao IN ('empresa_criada', 'empresa_criada_no_grupo')
		AND entidade_id = (SELECT empresa_id FROM grupo_vinculos WHERE grupo_id = $1 AND membro ORDER BY created_at DESC LIMIT 1)`, grupo).Scan(&porAcao); err != nil {
		t.Fatal(err)
	}
	if porAcao != 2 {
		t.Fatalf("esperava as duas auditorias da empresa criada, vieram %d", porAcao)
	}
}

// EMP-02b (revisão): a função app_grupo_vincular_membro não confia nos argumentos. Chamada direta, como nitrous_app dentro da empresa.
func TestGrupoEconomicoFuncaoVincularMembroSeProtege(t *testing.T) {
	h := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var max int
	if err := h.db.App.QueryRow(ctx, `SELECT app_grupo_max_empresas()`).Scan(&max); err != nil || max != iam.MaxEmpresasGrupo {
		t.Fatalf("o teto do SQL (%d, %v) deve ser o do Go (%d)", max, err, iam.MaxEmpresasGrupo)
	}
	_, email := h.empresa("Funcao Grupo")
	a, _ := grupoEntrar(t, h, email)
	for i := 1; i < max; i++ { // fecha o grupo no teto
		expect(t, a.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Funcao Grupo " + strconv.Itoa(i)}), 201)
	}
	var grupo, pessoa string
	if err := h.db.Sys.QueryRow(ctx, `SELECT v.grupo_id::text, v.pessoa_id::text FROM grupo_vinculos v JOIN users u ON u.id = v.user_id WHERE lower(u.email) = lower($1)`, email).Scan(&grupo, &pessoa); err != nil {
		t.Fatal(err)
	}
	// empresa avulsa, com um usuário-membro técnico solto (ainda sem vínculo)
	_, emailX := h.empresa("Funcao Avulsa")
	var tenantX, grupoAcessoX string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text, grupo_id::text FROM users WHERE lower(email) = lower($1)`, emailX).Scan(&tenantX, &grupoAcessoX); err != nil {
		t.Fatal(err)
	}
	novoUsuario := func(email string) string {
		var id string
		if err := h.db.Sys.QueryRow(ctx, `INSERT INTO users (id, tenant_id, email, senha_hash, nome, grupo_id, email_confirmado) VALUES (gen_random_uuid(), $1, $2, '!', 'Membro', $3, true) RETURNING id::text`,
			tenantX, email, grupoAcessoX).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	sufixo := strconv.Itoa(int(time.Now().UnixNano() % 1e9))
	membroX := novoUsuario("membro-" + sufixo + "@membro.nitrous.invalid")
	comum := novoUsuario("comum" + sufixo + "@funcao.test")
	chamar := func(grupo, pessoa, user string) string {
		tx, err := h.db.App.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantX); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `SELECT app_grupo_vincular_membro($1, $2, $3, 'Teste')`, grupo, pessoa, user)
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			return pg.Code
		}
		if err != nil {
			t.Fatal(err)
		}
		return ""
	}
	if c := chamar(grupo, pessoa, membroX); c != "NG001" {
		t.Fatalf("no teto esperava NG001, veio %q", c)
	}
	// outro grupo (com origem própria): a pessoa de um grupo não vale no outro
	_, email3 := h.empresa("Funcao Outro")
	b, _ := grupoEntrar(t, h, email3)
	expect(t, b.do("POST", "/v1/grupo-economico/empresas", map[string]any{"empresa": "Funcao Outro 1"}), 201)
	var grupoB, pessoaB string
	if err := h.db.Sys.QueryRow(ctx, `SELECT v.grupo_id::text, v.pessoa_id::text FROM grupo_vinculos v JOIN users u ON u.id = v.user_id WHERE lower(u.email) = lower($1)`, email3).Scan(&grupoB, &pessoaB); err != nil {
		t.Fatal(err)
	}
	for nome, args := range map[string][3]string{
		"pessoa de outro grupo":        {grupoB, pessoa, membroX},
		"pessoa sem vínculo":           {grupoB, "00000000-0000-4000-8000-000000000001", membroX},
		"usuário não é membro":         {grupoB, pessoaB, comum},
		"usuário que não é da empresa": {grupoB, pessoaB, "00000000-0000-4000-8000-000000000002"},
	} {
		if c := chamar(args[0], args[1], args[2]); c != "42501" {
			t.Fatalf("%s: esperava 42501, veio %q", nome, c)
		}
	}
	// o caminho feliz, para provar que as recusas acima não são só um erro geral
	if c := chamar(grupoB, pessoaB, membroX); c != "" {
		t.Fatalf("grupo com lugar e origem ativa deve aceitar, veio %q", c)
	}
}
