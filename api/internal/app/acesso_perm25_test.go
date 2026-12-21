package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

type cenario25 struct {
	t           *testing.T
	h           *harness
	dono        *client
	a, b        *client // a delega, b recebe
	idA, idB    uuid.UUID
	tenant      uuid.UUID
	grupoA      string
	delegavel   string
	naoDelegada string
}

func montar25(t *testing.T, nome string) cenario25 {
	t.Helper()
	h := setup(t)
	c, email := h.empresa(nome)
	x := cenario25{t: t, h: h, dono: c, tenant: tenantDe(t, h, email), delegavel: "cadastros.clientes.ver", naoDelegada: "cadastros.clientes.criar"}
	x.a, _ = usuarioNoGrupo(t, h, c, "Delegante "+nome, []string{x.delegavel, x.naoDelegada, "alcada.ver"})
	x.b, _ = usuarioNoGrupo(t, h, c, "Delegado "+nome, []string{"alcada.ver"})
	x.grupoA = "Delegante " + nome
	for grupo, dest := range map[string]*uuid.UUID{"Delegante " + nome: &x.idA, "Delegado " + nome: &x.idB} {
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.id FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = $1 AND u.tenant_id = $2`, grupo, x.tenant).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	return x
}

func (x cenario25) ligar() { modosPERM19(x.t, x.h, x.tenant, `{"delegacao":"ativo"}`) }

func (x cenario25) corpo(acoes ...string) map[string]any {
	return map[string]any{"para_usuario_id": x.idB.String(), "acoes": acoes, "motivo": "Férias do gerente",
		"fim": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)}
}

func (x cenario25) criar() string {
	x.t.Helper()
	r := x.a.do("POST", "/v1/delegacoes", x.corpo(x.delegavel))
	expect(x.t, r, 201)
	return r.M()["id"].(string)
}

func (x cenario25) sql(q string, args ...any) {
	x.t.Helper()
	if _, err := x.h.db.Sys.Exec(context.Background(), q, args...); err != nil {
		x.t.Fatal(err)
	}
}

// TestAcessoPERM25: bordas da delegação temporária (permissoes-v2.md §18, P7): desligada não muda nada, início e fim, revogação na hora,
// delegante que perde a permissão, profundidade 1, o que não se delega e a trilha via_delegacao.
func TestAcessoPERM25(t *testing.T) {
	x := montar25(t, "Delegacao")
	ver := func() int { return x.b.do("GET", "/v1/clientes", nil).Status }

	// desligada (padrão): nem cria, nem herda, e a empresa segue como sempre
	expect(t, x.a.do("POST", "/v1/delegacoes", x.corpo(x.delegavel)), 409)
	expect(t, x.b.do("GET", "/v1/clientes", nil), 403)

	x.ligar()
	id := x.criar()
	if ver() != 200 {
		t.Fatal("o delegado não herdou a permissão delegada")
	}
	// só herda o que foi delegado: criar cliente seguiu negado
	expect(t, x.b.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente Não Delegado", "Salvador")), 403)
	var me struct {
		Delegacoes []struct {
			ID     string `json:"id"`
			DeNome string `json:"de_nome"`
		} `json:"delegacoes"`
	}
	x.b.do("GET", "/v1/auth/me", nil).JSON(&me)
	if len(me.Delegacoes) != 1 {
		t.Fatalf("a faixa da tela precisa de uma delegação: %+v", me.Delegacoes)
	}
	// quem delegou segue com o que tinha (delegar não tira)
	expect(t, x.a.do("GET", "/v1/clientes", nil), 200)

	// borda do início: ainda não começou
	x.sql(`UPDATE delegacoes SET inicio = now() + interval '1 hour', fim = now() + interval '2 hours' WHERE id = $1`, id)
	if ver() != 403 {
		t.Fatal("delegação que ainda não começou valeu")
	}
	// começou agora há pouco
	x.sql(`UPDATE delegacoes SET inicio = now() - interval '1 second', fim = now() + interval '1 hour' WHERE id = $1`, id)
	if ver() != 200 {
		t.Fatal("delegação recém-começada não valeu")
	}
	// borda do fim: venceu
	x.sql(`UPDATE delegacoes SET inicio = now() - interval '2 hours', fim = now() - interval '1 second' WHERE id = $1`, id)
	if ver() != 403 {
		t.Fatal("delegação vencida valeu")
	}
	// revogação vale na hora
	x.sql(`UPDATE delegacoes SET inicio = now() - interval '1 minute', fim = now() + interval '1 day' WHERE id = $1`, id)
	if ver() != 200 {
		t.Fatal("delegação vigente não valeu")
	}
	expect(t, x.b.do("POST", "/v1/delegacoes/"+id+"/revogar", nil), 403) // o delegado não revoga a própria
	expect(t, x.a.do("POST", "/v1/delegacoes/"+id+"/revogar", nil), 204)
	if ver() != 403 {
		t.Fatal("delegação revogada seguiu valendo")
	}
	expect(t, x.a.do("POST", "/v1/delegacoes/"+id+"/revogar", nil), 404)

	// o delegante que perde a permissão tira a ação do delegado na hora (P7)
	id = x.criar()
	if ver() != 200 {
		t.Fatal("nova delegação não valeu")
	}
	x.sql(`UPDATE grupos_acesso SET permissoes = ARRAY['alcada.ver'] WHERE nome = $1 AND tenant_id = $2`, x.grupoA, x.tenant)
	if ver() != 403 {
		t.Fatal("delegante sem a permissão seguiu delegando")
	}
	x.sql(`UPDATE grupos_acesso SET permissoes = ARRAY[$3::text,$4::text,'alcada.ver'] WHERE nome = $1 AND tenant_id = $2`, x.grupoA, x.tenant, x.delegavel, x.naoDelegada)
	x.sql(`UPDATE users SET ativo = false WHERE id = $1`, x.idA)
	if ver() != 403 {
		t.Fatal("delegante desativado seguiu delegando")
	}
	x.sql(`UPDATE users SET ativo = true WHERE id = $1`, x.idA)
	_ = id
}

// Regras de criação: o que não se delega, o que o delegante não tem, prazo, profundidade 1 e quem cria.
func TestAcessoPERM25Criacao(t *testing.T) {
	x := montar25(t, "DelegCria")
	x.ligar()
	for _, acao := range []string{"*", "config.*", "config.grupos", "config.chaves_api", "config.acesso.x", "config.emergencia"} {
		expect(t, x.a.do("POST", "/v1/delegacoes", x.corpo(acao)), 422)
	}
	expect(t, x.a.do("POST", "/v1/delegacoes", x.corpo("financeiro.contas.ver")), 422) // o delegante não tem
	curto := x.corpo(x.delegavel)
	curto["fim"] = time.Now().Add(31 * 24 * time.Hour).UTC().Format(time.RFC3339)
	expect(t, x.a.do("POST", "/v1/delegacoes", curto), 422)
	passado := x.corpo(x.delegavel)
	passado["inicio"] = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	expect(t, x.a.do("POST", "/v1/delegacoes", passado), 422)
	consigo := x.corpo(x.delegavel)
	consigo["para_usuario_id"] = x.idA.String()
	expect(t, x.a.do("POST", "/v1/delegacoes", consigo), 422)
	expect(t, x.a.do("POST", "/v1/delegacoes", x.corpo()), 422)

	x.criar()
	// profundidade 1: quem recebeu não delega o que recebeu
	adiante := x.corpo(x.delegavel)
	adiante["para_usuario_id"] = x.idA.String()
	expect(t, x.b.do("POST", "/v1/delegacoes", adiante), 422)
	// o delegado só passa o que tem por conta própria
	// quem não administra grupos não cria em nome de outra pessoa
	outra := x.corpo(x.delegavel)
	outra["de_usuario_id"] = x.idA.String()
	expect(t, x.b.do("POST", "/v1/delegacoes", outra), 403)
	// o administrador cria em nome do delegante, dentro do que o delegante tem
	expect(t, x.dono.do("POST", "/v1/delegacoes", outra), 201)
	// listas: a pessoa vê as dela; a empresa inteira só quem administra
	expect(t, x.b.do("GET", "/v1/delegacoes?todas=true", nil), 403)
	var l []map[string]any
	x.b.do("GET", "/v1/delegacoes", nil).JSON(&l)
	if len(l) < 1 {
		t.Fatal("o delegado não vê as delegações que recebeu")
	}
	var todas []map[string]any
	x.dono.do("GET", "/v1/delegacoes?todas=true", nil).JSON(&todas)
	if len(todas) != 2 {
		t.Fatalf("a empresa tem 2 delegações, a lista trouxe %d", len(todas))
	}
}

// A trilha: a ação feita só por causa da delegação grava via_delegacao; o que a pessoa faz com a própria permissão não leva a marca.
// Chave de API e MCP nunca criam nem herdam delegação.
func TestAcessoPERM25Trilha(t *testing.T) {
	x := montar25(t, "DelegTrilha")
	x.ligar()
	r := x.a.do("POST", "/v1/delegacoes", x.corpo(x.delegavel, x.naoDelegada))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, x.b.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente Via Delegacao", "Salvador")), 201)
	contar := func(q string, args ...any) int {
		var n int
		if err := x.h.db.Sys.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := contar(`SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND ator_id = $2 AND via_delegacao = $3`, x.tenant, x.idB, id); n == 0 {
		t.Fatal("a ação feita pela delegação não gravou via_delegacao")
	}
	expect(t, x.a.do("POST", "/v1/clientes", clientePF("52998224725", "Cliente Do Delegante", "Salvador")), 201)
	if n := contar(`SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND ator_id = $2 AND via_delegacao IS NOT NULL`, x.tenant, x.idA); n != 0 {
		t.Fatalf("a ação do próprio delegante levou a marca: %d", n)
	}
	// chave de API: nunca delega
	p := authctx.Principal{TenantID: x.tenant, UserID: x.idB, Tipo: "chave_api", Canal: "mcp", Perms: []string{"*"}, AcessoModos: map[string]string{"delegacao": "ativo"}}
	_, err := x.h.app.IAM.CriarDelegacao(authctx.With(context.Background(), p), iam.DelegacaoAcessoIn{ParaUsuarioID: x.idA, Acoes: []string{x.delegavel}, Motivo: "teste", Fim: time.Now().Add(time.Hour)})
	if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden {
		t.Fatalf("a chave de API não delega (403), veio %v", err)
	}
}

// §12.7 item 3: quem recebeu delegação do solicitante, vigente durante o pedido, não decide o pedido dele; outra pessoa com a permissão decide.
func TestAcessoPERM25NaoAprovaPedidoDoDelegante(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Deleg Aprova")
	x := montarVendas(t, c)
	b, _ := usuarioNoGrupo(t, h, c, "Delegado Aprova", []string{"alcada.ver"})
	outro, _ := usuarioNoGrupo(t, h, c, "Outro Aprovador", []string{"alcada.aprovar", "alcada.ver"})
	tenant := tenantDe(t, h, email)
	modosPERM19(t, h, tenant, `{"vendas":"ativo","delegacao":"ativo"}`)
	var idB uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.id FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = 'Delegado Aprova' AND u.tenant_id = $1`, tenant).Scan(&idB); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite_desconto": "5,00", "ativo": true}), 200)
	ap := solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, x, "5", "12", "68,64"))
	r := c.do("POST", "/v1/delegacoes", map[string]any{"para_usuario_id": idB.String(), "acoes": []string{"alcada.aprovar"}, "motivo": "Férias",
		"fim": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	expect(t, r, 201)
	expect(t, b.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
	expect(t, outro.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
}

// Isolamento: a delegação de uma empresa não aparece para outra e a FK composta recusa pessoa de outra empresa.
func TestIsolamentoAcessoPERM25(t *testing.T) {
	x := montar25(t, "DelegIsola")
	x.ligar()
	id := x.criar()
	outra, emailB := x.h.empresa("Deleg Outra")
	tb := tenantDe(t, x.h, emailB)
	var n int
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM delegacoes WHERE tenant_id = $1`, tb).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a outra empresa não tem delegação: %d %v", n, err)
	}
	var l []map[string]any
	outra.do("GET", "/v1/delegacoes?todas=true", nil).JSON(&l)
	if len(l) != 0 {
		t.Fatal("a outra empresa enxergou delegação alheia")
	}
	expect(t, outra.do("POST", "/v1/delegacoes/"+id+"/revogar", nil), 404)
	var userB uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE email = $1`, emailB).Scan(&userB); err != nil {
		t.Fatal(err)
	}
	// FK composta (tenant_id, usuário): pessoa da outra empresa não entra na delegação desta
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO delegacoes(id, tenant_id, de_usuario_id, para_usuario_id, acoes, motivo, inicio, fim, criada_por)
		VALUES (gen_random_uuid(), $1, $2, $3, ARRAY['alcada.ver'], 'x', now(), now() + interval '1 day', $2)`, x.tenant, x.idA, userB); err == nil {
		t.Fatal("FK cruzada aceita")
	}
}
