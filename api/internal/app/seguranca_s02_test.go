package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
)

// S-02: melhorias não bloqueantes da revisão de segurança.

// sysConn abre uma conexão direta como nitrous_sys (o papel do pool Sys da API).
func sysConn(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dbtest.Ambiente().Sys)
	if err != nil {
		t.Fatalf("conectar como nitrous_sys: %v", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

// O papel do pool Sys não é superusuário, não ignora o RLS e só tem os grants dos fluxos de login/OAuth/links.
func TestS02PapelSysSemPoderes(t *testing.T) {
	h := setup(t)
	h.empresa("Sys Papel")
	ctx := context.Background()
	conn := sysConn(t)

	var super, bypass, criaDB, criaPapel bool
	if err := conn.QueryRow(ctx, `SELECT rolsuper, rolbypassrls, rolcreatedb, rolcreaterole FROM pg_roles WHERE rolname = current_user`).Scan(&super, &bypass, &criaDB, &criaPapel); err != nil {
		t.Fatal(err)
	}
	if super || bypass || criaDB || criaPapel {
		t.Fatalf("nitrous_sys com poder demais: super=%v bypassrls=%v createdb=%v createrole=%v", super, bypass, criaDB, criaPapel)
	}

	// o que o login precisa continua funcionando entre empresas
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil || n == 0 {
		t.Fatalf("o login precisa ler users entre empresas: %d %v", n, err)
	}
	if _, err := conn.Exec(ctx, `UPDATE users SET ultimo_login = now()`); err != nil {
		t.Fatalf("o login grava ultimo_login: %v", err)
	}

	// o resto é negado: tabelas de negócio, colunas fora da lista, DDL, arquivos e programas do servidor
	negados := map[string]string{
		"tabela de negócio":    `SELECT count(*) FROM pedidos`,
		"cadastro de pessoas":  `SELECT count(*) FROM pessoas`,
		"catálogo de itens":    `SELECT count(*) FROM itens`,
		"coluna fora da lista": `UPDATE users SET senha_hash = 'x'`,
		"troca de grupo":       `UPDATE users SET grupo_id = grupo_id`,
		"apagar usuário":       `DELETE FROM users`,
		"permissões do grupo":  `UPDATE grupos_acesso SET permissoes = '{*}'`,
		"DDL":                  `CREATE TABLE s02_x (id int)`,
		"derrubar tabela":      `DROP TABLE users`,
		"arquivo do servidor":  `SELECT pg_read_file('/etc/passwd')`,
		"programa do servidor": `COPY (SELECT 1) TO PROGRAM 'true'`,
		"criar papel":          `CREATE ROLE s02_x`,
		"funcionário (CPF)":    `SELECT nome FROM funcionarios`,
	}
	for nome, sql := range negados {
		if _, err := conn.Exec(ctx, sql); err == nil {
			t.Errorf("%s: nitrous_sys não deveria conseguir `%s`", nome, sql)
		}
	}

	// os links públicos só resolvem token → (empresa, id), pelas funções; token vazio ou desconhecido não devolve nada
	for _, tab := range []string{"pedidos", "notas_fiscais"} {
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM app_link_documento($1, 'naoexiste')`, tab).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: token desconhecido devolveu %d (%v)", tab, n, err)
		}
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM app_link_documento('users', 'x')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("tabela fora da lista deveria devolver vazio: %d %v", n, err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM app_link_cotacao('')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("cotação com token vazio: %d %v", n, err)
	}

	// o papel da aplicação não executa as funções de link nem enxerga os clientes OAuth (S-02 item 2)
	if _, err := h.db.App.Exec(ctx, `SELECT * FROM app_link_documento('pedidos', 'x')`); err == nil {
		t.Error("nitrous_app não deveria executar app_link_documento")
	}
	for _, sql := range []string{`SELECT count(*) FROM oauth_clients`, `INSERT INTO oauth_clients (id, nome, redirect_uris) VALUES (gen_random_uuid(), 'x', '{}')`, `DELETE FROM oauth_clients`} {
		if _, err := h.db.App.Exec(ctx, sql); err == nil {
			t.Errorf("nitrous_app não deveria acessar oauth_clients: %s", sql)
		}
	}
}

// A API inteira roda com o pool Sys sem superusuário: login, refresh e cadastro (nitrous_app) já passam pelo harness;
// aqui, o cadastro de e-mail repetido continua dando a mensagem amigável.
func TestS02CadastroEmailRepetido(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Sys Repetido")
	r := h.anon().do("POST", "/v1/auth/cadastro", map[string]any{"empresa": "Outra", "nome": "Fulano", "email": strings.ToUpper(email), "senha": "senha-forte-123"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "já tem cadastro") {
		t.Fatalf("mensagem: %s", r.Body)
	}
}

// NITROUS_CADASTRO_ABERTO=false: o cadastro público responde 403 e a tela de login fica sabendo.
func TestS02CadastroFechado(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Cad Aberto")

	var op map[string]any
	r := h.anon().do("GET", "/v1/auth/opcoes", nil)
	expect(t, r, 200)
	r.JSON(&op)
	if op["cadastro_aberto"] != true {
		t.Fatalf("padrão deveria ser aberto: %v", op)
	}

	h.app.IAM.CadastroAberto = false
	r = h.anon().do("GET", "/v1/auth/opcoes", nil)
	expect(t, r, 200)
	r.JSON(&op)
	if op["cadastro_aberto"] != false {
		t.Fatalf("fechado: %v", op)
	}
	r = h.anon().do("POST", "/v1/auth/cadastro", map[string]any{"empresa": "Intrusa", "nome": "Quem", "email": "intrusa@nitrous.test", "senha": "senha-forte-123"})
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "fechado") {
		t.Fatalf("mensagem do 403: %s", r.Body)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM tenants WHERE nome = 'Intrusa'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a empresa não pode ter sido criada: %d %v", n, err)
	}
	// quem já tem conta continua entrando
	expect(t, tentaLogin(h, email, "senha-forte-123"), 200)
}

func TestS02ConfigCadastroAberto(t *testing.T) {
	for valor, fechado := range map[string]bool{"": false, "true": false, "1": false, "false": true, "FALSE": true, "0": true, "nao": true} {
		t.Setenv("NITROUS_CADASTRO_ABERTO", valor)
		if c := config.Load(); c.CadastroFechado != fechado {
			t.Errorf("NITROUS_CADASTRO_ABERTO=%q: CadastroFechado=%v, esperava %v", valor, c.CadastroFechado, fechado)
		}
	}
}

// Listar grupos de acesso exige permissão: quem só vende não vê as permissões dos grupos da empresa.
func TestS02GruposAcessoExigePermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Grupos Perm")
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)

	novoUsuario := func(nome, email string, perms []string) *client {
		var g map[string]any
		r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": perms})
		expect(t, r, 201)
		r.JSON(&g)
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": g["id"], "senha": "senha-forte-123"}}), 201)
		return login(t, h, email, "senha-forte-123")
	}

	expect(t, h.anon().do("GET", "/v1/grupos-acesso", nil), 401)
	expect(t, c.do("GET", "/v1/grupos-acesso", nil), 200)

	semPerm := novoUsuario("Caixa", "caixa@gruposperm.nitrous.test", []string{"vendas.vendas.ver"})
	expect(t, semPerm.do("GET", "/v1/grupos-acesso", nil), 403)

	for i, p := range []string{"config.grupos", "cadastros.funcionarios.ver", "cadastros.funcionarios.criar", "cadastros.funcionarios.editar"} {
		u := novoUsuario("Com "+p, "com"+string(rune('a'+i))+"@gruposperm.nitrous.test", []string{p})
		expect(t, u.do("GET", "/v1/grupos-acesso", nil), 200)
	}
}

// Os links novos têm 128 bits (26 caracteres em base32) e os antigos, de 80 bits (16 caracteres), continuam abrindo.
func TestS02LinksPublicosComTokenMaior(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Links Token")
	x := montarVendas(t, c)

	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	if len(tok) != 26 {
		t.Fatalf("token do pedido com %d caracteres (%q); 128 bits em base32 são 26", len(tok), tok)
	}
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil), 200)

	antigo := "abcdefghij234567" // 80 bits, como os links já enviados
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET token = $2 WHERE id = $1`, id, antigo); err != nil {
		t.Fatal(err)
	}
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+antigo, nil), 200)
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil), 404)

}

// Código de gerente: o do próprio vendedor não vale, erros seguidos travam o vendedor e o acerto zera a conta.
func TestS02CodigoGerente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Gerente Codigo")
	x := montarVendas(t, c)
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vend := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vend = g["id"].(string)
		}
	}
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Paulo Vendedor", "email": "paulo@gerente.nitrous.test", "lojas": []string{loja},
		"desconto_max_pct": "10", "codigo_gerente": "9090", "acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}}), 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Gerente", "email": "marta@gerente.nitrous.test", "lojas": []string{loja}, "codigo_gerente": "7070", "acesso": map[string]any{"permitir": false}}), 201)
	vc := login(t, h, "paulo@gerente.nitrous.test", "vendedor-123")

	orc := func(codigo string) map[string]any {
		m := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "desconto": "20", "desconto_tipo": "percentual"}}}
		if codigo != "" {
			m["codigo_gerente"] = codigo
		}
		return m
	}

	// sem código, com o próprio código e com código desconhecido: recusado
	expect(t, vc.do("POST", "/v1/orcamentos", orc("")), 422)
	r := vc.do("POST", "/v1/orcamentos", orc("9090"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Código de gerente inválido") {
		t.Fatalf("o próprio código não pode autorizar: %s", r.Body)
	}
	expect(t, vc.do("POST", "/v1/orcamentos", orc("0000")), 422)
	// o código de outro funcionário autoriza, e o acerto devolve as vagas (3 erros anteriores contados)
	expect(t, vc.do("POST", "/v1/orcamentos", orc("7070")), 201)

	for i := 0; i < 4; i++ {
		expect(t, vc.do("POST", "/v1/orcamentos", orc("1111")), 422)
	}
	expect(t, vc.do("POST", "/v1/orcamentos", orc("2222")), 422) // 5º erro seguido
	r = vc.do("POST", "/v1/orcamentos", orc("7070"))             // o código certo durante o bloqueio também espera
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Errorf("429 sem Retry-After: %v", r.Header)
	}
	// o limite é por usuário: o administrador segue livre
	expect(t, c.do("POST", "/v1/orcamentos", orc("")), 201)
}
