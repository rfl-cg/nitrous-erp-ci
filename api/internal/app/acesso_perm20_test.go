package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PERM-20 (docs/modulos/permissoes-v2.md §16): aparelhos e regras de sessão. O bloqueio de aparelho é ato do administrador e vale sempre; o
// limite de sessões e o aparelho confiável são regras por grupo que só valem com o módulo «config» em «ativo» (compat e sombra não mudam
// nada). O administrador total nunca é recusado nem fica em somente leitura.

// cookieAparelho é um identificador de aparelho com o tamanho do cookie de verdade.
func cookieAparelho(nome string) string { return (nome + strings.Repeat("x", 43))[:43] }

// entradaPERM20 faz o login por um aparelho (modo=token com o cookie) e devolve a resposta crua.
func entradaPERM20(h *harness, email, senha, aparelho string) (int, map[string]any) {
	b, _ := json.Marshal(map[string]any{"email": email, "senha": senha})
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/auth/login?modo=token", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", uaChromeAndroid)
	if aparelho != "" {
		req.AddCookie(&http.Cookie{Name: "nitrous_aparelho", Value: aparelho})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, map[string]any{"erro": err.Error()}
	}
	defer res.Body.Close()
	corpo, _ := io.ReadAll(res.Body)
	m := map[string]any{}
	_ = json.Unmarshal(corpo, &m)
	return res.StatusCode, m
}

func sessaoDoAparelho(t *testing.T, h *harness, email, senha, aparelho string) sessaoWeb {
	t.Helper()
	st, m := entradaPERM20(h, email, senha, aparelho)
	if st != 200 || m["access_token"] == nil {
		t.Fatalf("login: %d %v", st, m)
	}
	return sessaoWeb{&client{h: h, token: m["access_token"].(string)}, m["refresh_token"].(string)}
}

// renovarPERM20 renova a sessão e troca o par de tokens dela.
func renovarPERM20(t *testing.T, s *sessaoWeb) {
	t.Helper()
	r := s.renovar()
	expect(t, r, 200)
	s.client = &client{h: s.h, token: r.M()["access_token"].(string)}
	s.refresh = r.M()["refresh_token"].(string)
}

// pessoaPERM20 cria um grupo com uma pessoa e tira a sessão do preparo: os testes contam só as que abrem.
func pessoaPERM20(t *testing.T, h *harness, adm *client, grupo string, perms []string) (id, gid, email string) {
	t.Helper()
	c, _ := usuarioNoGrupo(t, h, adm, grupo, perms)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	email = me["email"].(string)
	semSessaoDoCadastro(t, h, email)
	return me["user_id"].(string), grupoID(t, adm, grupo), email
}

func regraPERM20(t *testing.T, adm *client, grupo string, max int, aoExceder string, confiavel, com2FA bool) {
	t.Helper()
	regra := map[string]any{"grupo_id": grupo, "sessoes_max": max, "exige_confiavel": confiavel, "confiar_com_2fa": com2FA}
	if aoExceder != "" { // opcional: sem limite não há o que fazer ao passar dele
		regra["ao_exceder"] = aoExceder
	}
	expect(t, adm.do("PUT", "/v1/configuracoes/sessoes", map[string]any{"grupos": []map[string]any{regra}}), 200)
}

func sessoesVivas(t *testing.T, h *harness, usuario string) int {
	t.Helper()
	return contar(t, h, `SELECT count(DISTINCT family_id) FROM refresh_tokens WHERE user_id = $1 AND rotated_at IS NULL AND revoked_at IS NULL`, usuario)
}

const senhaGrupoPERM20 = "senha-do-grupo-123"

func TestAcessoPERM20LimiteDeSessoes(t *testing.T) {
	h := setup(t)
	adm, emailAdm := h.empresa("PERM20 Limite")
	tenant := tenantDe(t, h, emailAdm)
	uid, gid, email := pessoaPERM20(t, h, adm, "Caixa PERM20", []string{"cadastros.clientes.ver"})

	regraPERM20(t, adm, gid, 2, "encerrar_antiga", false, false)
	var regras struct {
		Modo    string
		EmVigor bool `json:"em_vigor"`
	}
	adm.do("GET", "/v1/configuracoes/sessoes", nil).JSON(&regras)
	if regras.Modo != "compat" || regras.EmVigor {
		t.Fatalf("modo padrão: %+v", regras)
	}

	// compat e sombra: a regra salva não limita ninguém
	for _, modo := range []string{`{}`, `{"config":"sombra"}`} {
		modosPERM19(t, h, tenant, modo)
		semSessaoDoCadastro(t, h, email)
		for _, a := range []string{"um", "dois", "tres"} {
			sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho(a))
		}
		if n := sessoesVivas(t, h, uid); n != 3 {
			t.Fatalf("%s não pode limitar: %d sessões", modo, n)
		}
	}

	// ativo: a entrada nova encerra só a sessão mais parada
	modosPERM19(t, h, tenant, `{"config":"ativo"}`)
	semSessaoDoCadastro(t, h, email)
	a := sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("a"))
	b := sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("b"))
	c := sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("c"))
	expect(t, a.do("GET", "/v1/eu/sessoes", nil), 401)
	if st := statusRefresh(h, a.refresh); st != 401 {
		t.Fatalf("a mais parada deveria cair: %d", st)
	}
	expect(t, b.do("GET", "/v1/eu/sessoes", nil), 200)
	expect(t, c.do("GET", "/v1/eu/sessoes", nil), 200)
	if n := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tipo = 'sessao_limite_excedido' AND tenant_id = $1`, tenant); n != 1 {
		t.Fatalf("alerta de limite: %d", n)
	}
	// a renovação não abre sessão nova: não conta no limite
	renovarPERM20(t, &b)
	if n := sessoesVivas(t, h, uid); n != 2 {
		t.Fatalf("depois de renovar: %d", n)
	}

	// recusar: a terceira não entra; o mesmo aparelho substitui a própria sessão
	regraPERM20(t, adm, gid, 2, "recusar", false, false)
	st, m := entradaPERM20(h, email, senhaGrupoPERM20, cookieAparelho("d"))
	if st != 403 || m["type"] != "/problemas/limite-de-sessoes" {
		t.Fatalf("recusa: %d %v", st, m)
	}
	sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("c"))
	if n := sessoesVivas(t, h, uid); n != 2 {
		t.Fatalf("mesmo aparelho: %d", n)
	}
	expect(t, b.do("GET", "/v1/eu/sessoes", nil), 200)

	// o administrador total nunca é recusado: a sessão mais parada dele sai
	regraPERM20(t, adm, grupoID(t, adm, "Administração"), 1, "recusar", true, false)
	dono := sessaoDoAparelho(t, h, emailAdm, "senha-forte-123", cookieAparelho("dono1"))
	dono2 := sessaoDoAparelho(t, h, emailAdm, "senha-forte-123", cookieAparelho("dono2"))
	expect(t, dono.do("GET", "/v1/eu/sessoes", nil), 401)
	expect(t, dono2.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Depois do limite", "permissoes": []string{"cadastros.clientes.ver"}}), 201)
}

// Entradas ao mesmo tempo não passam do limite: a trava do usuário serializa a contagem.
func TestAcessoPERM20LimiteConcorrente(t *testing.T) {
	h := setup(t)
	adm, emailAdm := h.empresa("PERM20 Corrida")
	tenant := tenantDe(t, h, emailAdm)
	uid, gid, email := pessoaPERM20(t, h, adm, "Corrida PERM20", []string{"cadastros.clientes.ver"})
	modosPERM19(t, h, tenant, `{"config":"ativo"}`)

	correr := func() (entraram, recusados int) {
		var wg sync.WaitGroup
		var mu sync.Mutex
		largada := make(chan struct{})
		for _, a := range []string{"w", "x", "y", "z"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-largada
				st, m := entradaPERM20(h, email, senhaGrupoPERM20, cookieAparelho(a))
				mu.Lock()
				defer mu.Unlock()
				switch {
				case st == 200:
					entraram++
				case st == 403 && m["type"] == "/problemas/limite-de-sessoes":
					recusados++
				default:
					t.Errorf("resposta inesperada: %d %v", st, m)
				}
			}()
		}
		close(largada)
		wg.Wait()
		return entraram, recusados
	}

	regraPERM20(t, adm, gid, 2, "recusar", false, false)
	if e, r := correr(); e != 2 || r != 2 {
		t.Fatalf("recusar: entraram %d, recusados %d", e, r)
	}
	if n := sessoesVivas(t, h, uid); n != 2 {
		t.Fatalf("recusar: %d sessões vivas", n)
	}

	regraPERM20(t, adm, gid, 1, "encerrar_antiga", false, false)
	semSessaoDoCadastro(t, h, email)
	if e, r := correr(); e != 4 || r != 0 {
		t.Fatalf("encerrar: entraram %d, recusados %d", e, r)
	}
	if n := sessoesVivas(t, h, uid); n != 1 {
		t.Fatalf("encerrar: %d sessões vivas", n)
	}
}

type aparelhoItem struct {
	ID        string
	Confiavel bool
	Sessoes   int
}

func aparelhosDe(t *testing.T, adm *client, usuario string) []aparelhoItem {
	t.Helper()
	r := adm.do("GET", "/v1/usuarios/"+usuario+"/aparelhos", nil)
	expect(t, r, 200)
	var out struct{ Itens []aparelhoItem }
	r.JSON(&out)
	return out.Itens
}

func TestAcessoPERM20AparelhoConfiavel(t *testing.T) {
	h := setup(t)
	avancar := relogioDe(h)
	adm, emailAdm := h.empresa("PERM20 Confiavel")
	tenant := tenantDe(t, h, emailAdm)
	uid, gid, email := pessoaPERM20(t, h, adm, "Vendas PERM20", []string{"cadastros.clientes.ver", "cadastros.clientes.criar"})
	cliente := func(nome string) map[string]any { return map[string]any{"nome": nome, "tipo_pessoa": "PF"} }
	restrito := func(s sessaoWeb) {
		t.Helper()
		r := s.do("POST", "/v1/clientes", cliente("Bloqueado"))
		expect(t, r, 403)
		if r.M()["type"] != "/problemas/aparelho-restrito" {
			t.Fatalf("esperava aparelho-restrito: %s", r.Body)
		}
		expect(t, s.do("GET", "/v1/clientes", nil), 200) // somente leitura
		if me := s.do("GET", "/v1/auth/me", nil).M(); me["aparelho_restrito"] != true {
			t.Fatalf("me: %v", me)
		}
	}
	regraPERM20(t, adm, gid, 0, "", true, false)

	// compat: a regra salva não restringe
	s := sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("loja"))
	expect(t, s.do("POST", "/v1/clientes", cliente("Antes")), 201)

	// ativo: a sessão que já existia continua aberta e passa a somente leitura na renovação (ninguém é deslogado)
	modosPERM19(t, h, tenant, `{"config":"ativo"}`)
	expect(t, s.do("GET", "/v1/clientes", nil), 200)
	renovarPERM20(t, &s)
	restrito(s)
	// confirmar pela própria pessoa só quando a regra deixa
	expect(t, s.do("POST", "/v1/eu/aparelho/confiar", map[string]any{"codigo": "123456"}), 403)

	// o administrador confia no aparelho
	lista := aparelhosDe(t, adm, uid)
	// o segundo é o do login que criou a pessoa (navegador sem cookie guardado), com a sessão já encerrada; o mais recente é o da loja
	if len(lista) != 2 || lista[0].Confiavel || lista[0].Sessoes != 1 || lista[1].Sessoes != 0 {
		t.Fatalf("aparelhos: %+v", lista)
	}
	expect(t, adm.do("POST", "/v1/usuarios/"+uid+"/aparelhos/"+lista[0].ID+"/confiar", map[string]any{"confiavel": true}), 204)
	renovarPERM20(t, &s)
	expect(t, s.do("POST", "/v1/clientes", cliente("Depois")), 201)
	// e a próxima entrada por ele já vem livre
	expect(t, sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("loja")).do("POST", "/v1/clientes", cliente("Volta")), 201)

	// pela própria pessoa, com a verificação em duas etapas que ela já tinha
	modosPERM19(t, h, tenant, `{}`)
	seg, _ := ligarDuasEtapas(t, h, sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("loja")).client)
	modosPERM19(t, h, tenant, `{"config":"ativo"}`)
	regraPERM20(t, adm, gid, 0, "", true, true)
	avancar(2)
	_, desafio := loginPendente(t, h, email, senhaGrupoPERM20)
	b, _ := json.Marshal(map[string]any{"desafio": desafio, "codigo": codigoAgora(t, h, seg), "metodo": "app"})
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/auth/2fa/verificar?modo=token", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "nitrous_aparelho", Value: cookieAparelho("casa")})
	r := h.anon().send(req)
	expect(t, r, 200)
	casa := sessaoWeb{&client{h: h, token: r.M()["access_token"].(string)}, r.M()["refresh_token"].(string)}
	restrito(casa)
	if me := casa.do("GET", "/v1/auth/me", nil).M(); me["aparelho_confirmavel"] != true {
		t.Fatalf("confirmável: %v", me)
	}
	expect(t, casa.do("POST", "/v1/eu/aparelho/confiar", map[string]any{"codigo": "000000"}), 422)
	avancar(2)
	expect(t, casa.do("POST", "/v1/eu/aparelho/confiar", map[string]any{"codigo": codigoAgora(t, h, seg)}), 204)
	renovarPERM20(t, &casa)
	expect(t, casa.do("POST", "/v1/clientes", cliente("Em casa")), 201)
}

func TestAcessoPERM20BloqueioEPermissoes(t *testing.T) {
	h := setup(t)
	adm, emailAdm := h.empresa("PERM20 Bloqueio")
	tenant := tenantDe(t, h, emailAdm)
	uid, _, email := pessoaPERM20(t, h, adm, "Estoque PERM20", []string{"cadastros.clientes.ver"})

	// o bloqueio é ato do administrador: vale mesmo em compat
	roubado := sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("roubado"))
	proprio := sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("proprio"))
	var alvo string
	for _, x := range listarSessoes(t, proprio.client, "/v1/eu/sessoes") {
		if !x.Atual {
			alvo = x.ID
		}
	}
	var aparelho string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT aparelho_id::text FROM refresh_tokens WHERE family_id = $1 LIMIT 1`, alvo).Scan(&aparelho); err != nil {
		t.Fatal(err)
	}
	base := "/v1/usuarios/" + uid + "/aparelhos/" + aparelho

	// sem usuarios.sessoes, sobre si mesmo e por chave de API: recusado
	expect(t, proprio.do("POST", base+"/bloquear", map[string]any{"motivo": "não posso"}), 403)
	var me map[string]any
	adm.do("GET", "/v1/auth/me", nil).JSON(&me)
	expect(t, adm.do("GET", "/v1/usuarios/"+me["user_id"].(string)+"/aparelhos", nil), 409)
	chave, _ := h.chaveMCP(t, adm, "PERM20 agente")
	expect(t, (&client{h: h, token: chave}).do("POST", base+"/bloquear", map[string]any{"motivo": "agente"}), 401)
	expect(t, adm.do("POST", base+"/bloquear", map[string]any{"motivo": "ab"}), 422)

	expect(t, adm.do("POST", base+"/bloquear", map[string]any{"motivo": "celular perdido"}), 204)
	expect(t, roubado.do("GET", "/v1/eu/sessoes", nil), 401)
	if st := statusRefresh(h, roubado.refresh); st != 401 {
		t.Fatalf("refresh do bloqueado: %d", st)
	}
	expect(t, proprio.do("GET", "/v1/eu/sessoes", nil), 200) // só o bloqueado cai
	st, m := entradaPERM20(h, email, senhaGrupoPERM20, cookieAparelho("roubado"))
	if st != 403 || m["type"] != "/problemas/aparelho-bloqueado" {
		t.Fatalf("nova entrada do bloqueado: %d %v", st, m)
	}
	if n := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tipo = 'sessao_aparelho_bloqueado' AND tenant_id = $1`, tenant); n != 1 {
		t.Fatalf("alerta do bloqueio: %d", n)
	}
	// senha errada num aparelho bloqueado não conta que ele está bloqueado
	if st, _ := entradaPERM20(h, email, "senha-errada-9", cookieAparelho("roubado")); st != 401 {
		t.Fatalf("senha errada: %d", st)
	}
	expect(t, adm.do("POST", base+"/confiar", map[string]any{"confiavel": true}), 409)
	expect(t, adm.do("POST", base+"/desbloquear", nil), 204)
	sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("roubado"))

	// encerrar todas
	r := adm.do("POST", "/v1/usuarios/"+uid+"/sessoes/encerrar-todas", map[string]any{"motivo": "desligamento"})
	expect(t, r, 200)
	if r.M()["encerradas"].(float64) != 2 {
		t.Fatalf("encerradas: %s", r.Body)
	}
	expect(t, proprio.do("GET", "/v1/eu/sessoes", nil), 401)

	// a empresa protege «config.grupos»: mudar a regra pede a confirmação reforçada (PERM-19)
	modosPERM19(t, h, tenant, `{"config":"ativo"}`)
	ligarAcaoPERM19(t, adm, "config.grupos", "senha", 0)
	exigeConfirmacao(t, adm.do("PUT", "/v1/configuracoes/sessoes", map[string]any{"grupos": []map[string]any{}}))
	exigeConfirmacao(t, adm.do("POST", base+"/bloquear", map[string]any{"motivo": "celular perdido"}))
}

// O navegador que entra sem o cookie ganha um identificador; o banco guarda só o hash.
func TestAcessoPERM20Cookie(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("PERM20 Cookie")
	r := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, r, 200)
	var valor string
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == "nitrous_aparelho" {
			if !c.HttpOnly || c.Path != "/v1/auth" {
				t.Fatalf("cookie do aparelho: %+v", c)
			}
			valor = c.Value
		}
	}
	if len(valor) != 43 {
		t.Fatalf("sem cookie de aparelho: %v", r.Header.Values("Set-Cookie"))
	}
	if n := contar(t, h, `SELECT count(*) FROM sessoes_aparelhos a JOIN users u ON u.id = a.usuario_id WHERE u.email = $1 AND a.impressao = sha256(convert_to('web|' || $2::text, 'UTF8'))`, email, valor); n != 1 {
		t.Fatalf("aparelho guardado pelo hash: %d", n)
	}
}

// Isolamento entre empresas das tabelas do PERM-20 (sessoes_aparelhos e sessoes_politicas) e da ligação em refresh_tokens.
func TestIsolamentoAcessoPERM20(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admA, emailA := h.empresa("PERM20 Iso A")
	admB, emailB := h.empresa("PERM20 Iso B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	grupoA := grupoID(t, admA, "Administração")
	var userA, userB uuid.UUID
	for _, x := range []struct {
		email string
		id    *uuid.UUID
	}{{emailA, &userA}, {emailB, &userB}} {
		if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, x.email).Scan(x.id); err != nil {
			t.Fatal(err)
		}
	}
	regraPERM20(t, admA, grupoA, 3, "", false, false)
	aparelhoA := uuid.New()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO sessoes_aparelhos (id, tenant_id, usuario_id, impressao) VALUES ($1, $2, $3, sha256('a'))`, aparelhoA, tenantA, userA); err != nil {
		t.Fatal(err)
	}
	// pela API, a pessoa e o grupo da outra empresa não existem
	expect(t, admB.do("GET", "/v1/usuarios/"+userA.String()+"/aparelhos", nil), 404)
	expect(t, admB.do("POST", "/v1/usuarios/"+userA.String()+"/aparelhos/"+aparelhoA.String()+"/bloquear", map[string]any{"motivo": "invasão"}), 404)
	expect(t, admB.do("PUT", "/v1/configuracoes/sessoes", map[string]any{"grupos": []map[string]any{{"grupo_id": grupoA, "sessoes_max": 1, "exige_confiavel": false, "confiar_com_2fa": false}}}), 422)

	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		for _, tabela := range []string{"sessoes_aparelhos", "sessoes_politicas"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, tenantA).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("a empresa B enxerga %d linha(s) de %s da A", n, tabela)
			}
		}
		for _, sql := range []string{`UPDATE sessoes_aparelhos SET bloqueado_em = now() WHERE tenant_id = $1`, `DELETE FROM sessoes_politicas WHERE tenant_id = $1`} {
			if tag, err := tx.Exec(ctx, sql, tenantA); err != nil || tag.RowsAffected() != 0 {
				t.Errorf("B alterou a A: %s %v %v", sql, tag, err)
			}
		}
		return nil
	})
	recusa := func(oque, sql string, args ...any) {
		t.Helper()
		txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, sql, args...); err == nil {
				t.Errorf("deveria recusar: %s", oque)
			}
			return nil
		})
	}
	const insAparelho = `INSERT INTO sessoes_aparelhos (id, tenant_id, usuario_id, impressao) VALUES (gen_random_uuid(), $1, $2, sha256('b'))`
	recusa("gravar aparelho na empresa A", insAparelho, tenantA, userA)
	recusa("aparelho da B apontando para a pessoa da A", insAparelho, tenantB, userA)
	const insRegra = `INSERT INTO sessoes_politicas (tenant_id, grupo_id, sessoes_max) VALUES ($1, $2, 1)`
	recusa("gravar regra na empresa A", insRegra, tenantA, grupoA)
	recusa("regra da B apontando para o grupo da A", insRegra, tenantB, grupoA)
	recusa("sessão da B apontando para o aparelho da A", `UPDATE refresh_tokens SET aparelho_id = $1 WHERE user_id = $2`, aparelhoA, userB)
}

// Achados baixos da revisão do PERM-20: o aparelho bloqueado nunca some do corte de 100, a entrada recusada deixa rastro e quem salva a regra
// não se tranca em somente leitura.
func TestAcessoPERM20Achados(t *testing.T) {
	h := setup(t)
	adm, emailAdm := h.empresa("PERM20 Achados")
	tenant := tenantDe(t, h, emailAdm)
	uid, _, email := pessoaPERM20(t, h, adm, "Estoque Achados", []string{"cadastros.clientes.ver"})

	// 1. um bloqueado antigo entre 105 aparelhos mais novos continua na lista
	sessaoDoAparelho(t, h, email, senhaGrupoPERM20, cookieAparelho("velho"))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE sessoes_aparelhos SET visto_em = now() - interval '300 days', bloqueado_em = now(), bloqueio_motivo = 'perdido' WHERE usuario_id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO sessoes_aparelhos (id, tenant_id, usuario_id, impressao, visto_em)
		SELECT gen_random_uuid(), $1, $2, sha256(convert_to('lote' || g::text, 'UTF8')), now() - (g || ' minutes')::interval FROM generate_series(1, 105) g`, tenant, uid); err != nil {
		t.Fatal(err)
	}
	r := adm.do("GET", "/v1/usuarios/"+uid+"/aparelhos", nil)
	expect(t, r, 200)
	itens, _ := r.M()["itens"].([]any)
	if len(itens) != 100 || itens[0].(map[string]any)["bloqueado_em"] == nil {
		t.Fatalf("o bloqueado deveria vir primeiro entre %d itens: %s", len(itens), r.Body)
	}

	// 2. a entrada recusada pelo aparelho bloqueado deixa rastro na trilha
	if st, _ := entradaPERM20(h, email, senhaGrupoPERM20, cookieAparelho("velho")); st != 403 {
		t.Fatalf("a entrada do bloqueado deveria ser recusada: %d", st)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'sessao' AND acao = 'entrada_recusada_aparelho_bloqueado' AND entidade_id = $2`, tenant, uid); n != 1 {
		t.Fatalf("a recusa deveria estar na trilha (achei %d)", n)
	}

	// 3. quem administra grupos sem ser dono não se tranca: exigir aparelho confiável no próprio grupo, sem confiar neste aparelho, é recusado
	_, gid, emailG := pessoaPERM20(t, h, adm, "Gerente Achados", []string{"config.grupos"})
	g := sessaoDoAparelho(t, h, emailG, senhaGrupoPERM20, cookieAparelho("gerente"))
	trava := map[string]any{"grupos": []map[string]any{{"grupo_id": gid, "sessoes_max": 0, "exige_confiavel": true, "confiar_com_2fa": false}}}
	expect(t, g.do("PUT", "/v1/configuracoes/sessoes", trava), 409)
	if n := contar(t, h, `SELECT count(*) FROM sessoes_politicas WHERE grupo_id = $1`, gid); n != 0 {
		t.Fatalf("a regra recusada foi gravada")
	}
	// o dono pode, e uma regra que não restringe o aparelho também
	expect(t, adm.do("PUT", "/v1/configuracoes/sessoes", trava), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM sessoes_politicas WHERE grupo_id = $1`, gid); err != nil {
		t.Fatal(err)
	}
	expect(t, g.do("PUT", "/v1/configuracoes/sessoes", map[string]any{"grupos": []map[string]any{{"grupo_id": gid, "sessoes_max": 5, "exige_confiavel": false, "confiar_com_2fa": false}}}), 200)
}
