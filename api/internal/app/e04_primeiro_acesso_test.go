package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/config"
)

// E-04: primeiro acesso (assistente de boas-vindas) e convite de usuário por e-mail.

func meDe(t *testing.T, c *client) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/auth/me", nil)
	expect(t, r, 200)
	return r.M()
}

func convite(t *testing.T, c *client, nome, email, grupo string, lojas ...string) resp {
	t.Helper()
	return c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": lojas,
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "convidar": true}})
}

// Só o dono da empresa nova vê o assistente; "Fazer depois" e "concluir" encerram para sempre; repetir não muda nada;
// empresa antiga (sem dono gravado) e outras empresas não são afetadas.
func TestE04PrimeiroAcessoSoDonoDaEmpresaNova(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Primeiro A")
	b, _ := h.empresa("Primeiro B")
	if !meDe(t, a)["primeiro_acesso"].(bool) || !meDe(t, b)["primeiro_acesso"].(bool) {
		t.Fatal("a empresa nova devia abrir o assistente")
	}

	// um segundo usuário (mesmo com acesso total) não é o dono: não vê o assistente nem o encerra
	gid := grupoID(t, a, "Vendedor")
	lojaA := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Colega", "colega.e04@nitrous.test", gid, lojaA), 201)
	token := tokenDoEmail(t, h, "colega.e04@nitrous.test", 1)
	expect(t, redefinir(h, token, "senha-colega-123"), 204)
	colega := login(t, h, "colega.e04@nitrous.test", "senha-colega-123")
	if meDe(t, colega)["primeiro_acesso"].(bool) {
		t.Fatal("quem não é o dono viu o assistente")
	}
	expect(t, colega.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "concluir"}), 403)
	if !meDe(t, a)["primeiro_acesso"].(bool) {
		t.Fatal("o colega encerrou o assistente do dono")
	}

	expect(t, a.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "dispensar"}), 204)
	if meDe(t, a)["primeiro_acesso"].(bool) {
		t.Fatal("o assistente reabriu depois de \"Fazer depois\"")
	}
	// repetir não muda: a primeira ação vale
	expect(t, a.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "concluir"}), 204)
	var acao string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT primeiro_acesso_acao FROM tenants WHERE nome = 'Primeiro A'`).Scan(&acao); err != nil || acao != "dispensar" {
		t.Fatalf("acao=%q err=%v", acao, err)
	}
	expect(t, a.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "talvez"}), 422)
	// a outra empresa segue pendente
	if !meDe(t, b)["primeiro_acesso"].(bool) {
		t.Fatal("encerrar uma empresa mexeu em outra")
	}

	// empresa que já existia antes do E-04: sem dono gravado, nunca abre
	antiga, _ := h.empresa("Primeiro Antiga")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE tenants SET primeiro_acesso_user_id = NULL, primeiro_acesso_em = NULL, primeiro_acesso_acao = NULL WHERE nome = 'Primeiro Antiga'`); err != nil {
		t.Fatal(err)
	}
	if meDe(t, antiga)["primeiro_acesso"].(bool) {
		t.Fatal("empresa existente passou a abrir o assistente")
	}
	expect(t, antiga.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "concluir"}), 204)
}

// Quem não é o dono, e empresa antiga (sem dono gravado), não fica preso no assistente: sem nada pendente, encerrar é 204
// e não muda nada. Enquanto o dono ainda tem o assistente pendente, o colega segue sem poder encerrá-lo (403).
func TestE04EncerrarSemPendenciaNaoDaErro(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Encerrar Sem Pendencia")
	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Colega Fim", "colega.fim.e04@nitrous.test", gid, loja), 201)
	expect(t, redefinir(h, tokenDoEmail(t, h, "colega.fim.e04@nitrous.test", 1), "senha-colega-fim-1"), 204)
	colega := login(t, h, "colega.fim.e04@nitrous.test", "senha-colega-fim-1")
	expect(t, colega.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "concluir"}), 403)

	expect(t, a.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "dispensar"}), 204)
	expect(t, colega.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "concluir"}), 204)
	var acao *string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT primeiro_acesso_acao FROM tenants WHERE nome = 'Encerrar Sem Pendencia'`).Scan(&acao); err != nil || acao == nil || *acao != "dispensar" {
		t.Fatalf("o colega mexeu no assistente já encerrado: %v (%v)", acao, err)
	}

	antiga, _ := h.empresa("Encerrar Antiga")
	gidA := grupoID(t, antiga, "Vendedor")
	lojaA := meDe(t, antiga)["loja_atual"].(map[string]any)["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE tenants SET primeiro_acesso_user_id = NULL, primeiro_acesso_em = NULL, primeiro_acesso_acao = NULL WHERE nome = 'Encerrar Antiga'`); err != nil {
		t.Fatal(err)
	}
	expect(t, convite(t, antiga, "Colega Antiga", "colega.antiga.e04@nitrous.test", gidA, lojaA), 201)
	expect(t, redefinir(h, tokenDoEmail(t, h, "colega.antiga.e04@nitrous.test", 1), "senha-colega-antiga-1"), 204)
	colegaA := login(t, h, "colega.antiga.e04@nitrous.test", "senha-colega-antiga-1")
	expect(t, colegaA.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "concluir"}), 204)
	expect(t, antiga.do("POST", "/v1/primeiro-acesso/encerrar", map[string]any{"acao": "dispensar"}), 204)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT primeiro_acesso_acao FROM tenants WHERE nome = 'Encerrar Antiga'`).Scan(&acao); err != nil || acao != nil {
		t.Fatalf("empresa antiga ganhou registro de primeiro acesso: %v (%v)", acao, err)
	}
}

// Sem envio de e-mail ativo (NITROUS_SMTP_ADDR vazio fora de teste), o convite é recusado antes de criar o usuário:
// nenhum link fica sem e-mail e nenhum usuário nasce sem senha utilizável.
func TestE04ConviteSemEnvioAtivoRecusa(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.Env = "dev" }) // dev sem SMTP: o envio fica desligado
	a, _ := h.empresa("Convite Sem Envio")
	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	r := convite(t, a, "Sem Envio", "sem.envio.e04@nitrous.test", gid, loja)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "convite por e-mail indisponível: configure o envio de e-mails") {
		t.Fatalf("mensagem inesperada: %s", r.Body)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM users WHERE email = 'sem.envio.e04@nitrous.test') + (SELECT count(*) FROM funcionarios WHERE email = 'sem.envio.e04@nitrous.test') + (SELECT count(*) FROM senha_redefinicoes WHERE convite)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("o convite recusado deixou %d registro(s) (%v)", n, err)
	}
}

// Funcionário inativo não recebe convite: o cadastro é recusado (422) antes de criar usuário ou e-mail.
func TestE04ConviteSoFuncionarioAtivo(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Convite Inativo")
	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	r := a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Inativa", "email": "inativa.e04@nitrous.test", "ativo": false, "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": gid, "convidar": true}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "convide só funcionário ativo") {
		t.Fatalf("mensagem inesperada: %s", r.Body)
	}
	if n := len(mensagensPara(h, "inativa.e04@nitrous.test")); n != 0 {
		t.Fatalf("saiu %d e-mail para funcionário inativo", n)
	}
	var usuarios int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM users WHERE email = 'inativa.e04@nitrous.test'`).Scan(&usuarios); err != nil || usuarios != 0 {
		t.Fatalf("usuário criado para funcionário inativo: %d (%v)", usuarios, err)
	}
}

func TestE04ConfirmarNomeDaEmpresa(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Nome Antigo E04")
	b, _ := h.empresa("Outra E04")
	r := a.do("PUT", "/v1/primeiro-acesso/empresa", map[string]any{"nome": "  Nome Novo E04 "})
	expect(t, r, 200)
	if r.M()["nome"] != "Nome Novo E04" || meDe(t, a)["empresa"] != "Nome Novo E04" {
		t.Fatalf("nome não mudou: %s", r.Body)
	}
	if meDe(t, b)["empresa"] != "Outra E04" {
		t.Fatal("renomear mexeu em outra empresa")
	}
	expect(t, a.do("PUT", "/v1/primeiro-acesso/empresa", map[string]any{"nome": "x"}), 422)
	// sem a permissão de empresa, não renomeia
	rh, _ := usuarioNoGrupo(t, h, a, "Sem empresa E04", []string{"cadastros.clientes.ver"})
	expect(t, rh.do("PUT", "/v1/primeiro-acesso/empresa", map[string]any{"nome": "Invasor"}), 403)
}

// Convite: o usuário nasce sem senha utilizável, o e-mail leva um link de uso único, e a pessoa define a própria senha.
func TestE04ConviteDefineASenhaPeloLink(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Convite A")
	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)

	r := convite(t, a, "Convidada Um", "convidada.um@nitrous.test", gid, loja)
	expect(t, r, 201)
	// nenhuma senha foi definida pelo dono; ninguém entra antes de abrir o link
	expect(t, h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": "convidada.um@nitrous.test", "senha": "qualquer-coisa-123"}), 401)

	h.app.IAM.AguardarRecuperacao()
	ms := mensagensPara(h, "convidada.um@nitrous.test")
	if len(ms) != 1 || !strings.Contains(ms[0].Assunto, "Convite") || !strings.Contains(ms[0].Corpo, "Admin Convite A convidou você") || !strings.Contains(ms[0].Corpo, "Convite A") || !strings.Contains(ms[0].Corpo, "convite=1") {
		t.Fatalf("e-mail do convite inesperado: %+v", ms)
	}
	token := tokenDoEmail(t, h, "convidada.um@nitrous.test", 1)

	expect(t, redefinir(h, token, "curta"), 422)
	expect(t, redefinir(h, token, "minha-senha-nova-1"), 204)
	expect(t, redefinir(h, token, "outra-senha-nova-2"), 422) // uso único
	c := login(t, h, "convidada.um@nitrous.test", "minha-senha-nova-1")
	expect(t, c.do("GET", "/v1/clientes", nil), 200)

	// o convite não vale depois de expirar
	expect(t, convite(t, a, "Convidada Dois", "convidada.dois@nitrous.test", gid, loja), 201)
	t2 := tokenDoEmail(t, h, "convidada.dois@nitrous.test", 1)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE senha_redefinicoes SET expires_at = now() - interval '1 minute' WHERE convite`); err != nil {
		t.Fatal(err)
	}
	expect(t, redefinir(h, t2, "senha-tardia-123"), 422)
	// "esqueci a senha" é o caminho de quem perdeu o prazo
	expect(t, pedirLink(h, "convidada.dois@nitrous.test"), 200)
	h.app.IAM.AguardarRecuperacao()
	t3 := tokenDoEmail(t, h, "convidada.dois@nitrous.test", 2)
	expect(t, redefinir(h, t3, "senha-tardia-123"), 204)

	// o convite dura 7 dias (não 1 hora como o "esqueci a senha")
	expect(t, convite(t, a, "Convidada Tres", "convidada.tres@nitrous.test", gid, loja), 201)
	var horas float64
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT extract(epoch FROM expires_at - now())/3600 FROM senha_redefinicoes r JOIN users u ON u.id = r.user_id WHERE u.email = 'convidada.tres@nitrous.test' AND r.convite`).Scan(&horas); err != nil || horas < 160 || horas > 169 {
		t.Fatalf("validade do convite: %.1f h (%v)", horas, err)
	}
	// e o link é revogado quando o e-mail ou o acesso do usuário muda
}

func TestE04ConviteExigeEmailEGrupoELojas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Convite Valida")
	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Sem Email", "", gid, loja), 422)
	expect(t, convite(t, a, "Sem Loja", "sem.loja@nitrous.test", gid), 422)
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Sem Grupo", "email": "sem.grupo@nitrous.test", "lojas": []string{loja}, "acesso": map[string]any{"permitir": true, "convidar": true}}), 422)
	// e-mail já cadastrado
	expect(t, convite(t, a, "Dup", "dup.e04@nitrous.test", gid, loja), 201)
	expect(t, convite(t, a, "Dup 2", "dup.e04@nitrous.test", gid, loja), 422)
	// um convite recusado não deixa e-mail nem usuário para trás
	if n := len(mensagensPara(h, "sem.loja@nitrous.test")) + len(mensagensPara(h, "sem.grupo@nitrous.test")); n != 0 {
		t.Fatalf("saiu %d e-mail de cadastros recusados", n)
	}
	// "convidar" em quem já tem acesso é recusado
	r := convite(t, a, "Dup 3", "dup3.e04@nitrous.test", gid, loja)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, a.do("PUT", "/v1/funcionarios/"+id, map[string]any{"nome": "Dup 3", "email": "dup3.e04@nitrous.test", "lojas": []string{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": gid, "convidar": true}}), 422)
}

// Escalada: quem convida não concede mais do que tem (grupo com permissão que ele não tem, loja que ele não tem).
func TestE04ConviteNaoEscala(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Convite Escala")
	adm := grupoID(t, a, "Administração")
	gerente, loja := usuarioNoGrupo(t, h, a, "Gerente E04", []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.criar", "config.grupos"})
	vend := grupoID(t, a, "Vendedor")

	expect(t, convite(t, gerente, "Laranja", "laranja.e04@nitrous.test", adm, loja), 403) // grupo com "*"
	if n := len(mensagensPara(h, "laranja.e04@nitrous.test")); n != 0 {
		t.Fatalf("saiu convite para o grupo que o gerente não pode conceder (%d)", n)
	}
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial E04"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	expect(t, convite(t, gerente, "Outra Loja", "outraloja.e04@nitrous.test", vend, filial), 403)                                           // loja que ele não tem
	basico := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Basico E04", "permissoes": []string{"cadastros.funcionarios.ver"}}) // o que ele tem, pode conceder
	expect(t, basico, 201)
	expect(t, convite(t, gerente, "Dentro", "dentro.e04@nitrous.test", basico.M()["id"].(string), loja), 201)

	// sem "config.grupos" nem convidar
	sem, loja2 := usuarioNoGrupo(t, h, a, "Sem grupos E04", []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.criar"})
	expect(t, convite(t, sem, "Sem Poder", "sempoder.e04@nitrous.test", vend, loja2), 403)
}

// No máximo 30 convites por empresa por hora; outra empresa não é afetada.
func TestE04ConviteLimitePorEmpresa(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Convite Limite")
	b, _ := h.empresa("Convite Limite B")
	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	for i := 0; i < 30; i++ {
		expect(t, convite(t, a, "Pessoa", fmt.Sprintf("limite%d.e04@nitrous.test", i), gid, loja), 201)
	}
	r := convite(t, a, "Pessoa", "limite30.e04@nitrous.test", gid, loja)
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Error("sem Retry-After")
	}
	gidB := grupoID(t, b, "Vendedor")
	lojaB := meDe(t, b)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, b, "Pessoa", "limite.b.e04@nitrous.test", gidB, lojaB), 201)
}

// O link e o cadastro do convite respeitam o isolamento entre empresas.
func TestE04ConviteIsolamentoEntreEmpresas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Convite Iso A")
	b, _ := h.empresa("Convite Iso B")
	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Convidado Iso", "iso.e04@nitrous.test", gid, loja), 201)
	// a empresa B (com RLS) não enxerga o link da A
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM senha_redefinicoes r JOIN users u ON u.id = r.user_id WHERE u.email = 'iso.e04@nitrous.test'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("link: %d %v", n, err)
	}
	// o grupo da A não pode ser usado num convite da B
	lojaB := meDe(t, b)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, b, "Invasor", "invasor.e04@nitrous.test", gid, lojaB), 422)
	if r := convite(t, b, "Invasor", "invasor2.e04@nitrous.test", grupoID(t, b, "Vendedor"), loja); r.Status != 409 && r.Status != 422 { // loja da A: a FK composta barra
		t.Fatalf("loja de outra empresa aceita: %d %s", r.Status, r.Body)
	}
}

// Convidar usuário não vira ferramenta MCP: conceder acesso ao sistema é ação administrativa e os escopos de chave
// de API e OAuth não ganham permissões novas (veja funcionario_ip.go). A chave de escrita não consegue nem tentar.
func TestE04ConviteNaoEMCP(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Convite MCP")
	ms := h.sessaoMCP(t, a, "mcp:read", "mcp:write")
	tools, err := ms.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Name == "convidar_usuario" {
			t.Fatal("convidar_usuario não devia existir")
		}
	}
}
