package app_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/totp"
)

// relogioDe troca o relógio do IAM por um que anda só quando o teste manda (de 30 em 30 s, o passo do TOTP): cada código vale uma vez, e
// um teste que entra várias vezes precisa de um código novo a cada entrada.
func relogioDe(h *harness) func(passos int) {
	var desvio atomic.Int64
	base := time.Now()
	h.app.IAM.Now = func() time.Time { return base.Add(time.Duration(desvio.Load())) }
	return func(passos int) { desvio.Add(int64(passos) * int64(totp.Passo)) }
}

func codigoAgora(t *testing.T, h *harness, segredo string) string {
	t.Helper()
	c, err := totp.Codigo(segredo, totp.PassoDe(h.app.IAM.Now()))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// ligarDuasEtapas liga a verificação da pessoa logada e devolve o segredo e os códigos de recuperação.
func ligarDuasEtapas(t *testing.T, h *harness, c *client) (string, []string) {
	t.Helper()
	r := c.do("POST", "/v1/auth/2fa/iniciar", nil)
	expect(t, r, 200)
	seg := r.M()["segredo"].(string)
	if uri := r.M()["uri"].(string); !strings.HasPrefix(uri, "otpauth://totp/") || !strings.Contains(uri, seg) {
		t.Fatalf("URI do QR: %s", uri)
	}
	r = c.do("POST", "/v1/auth/2fa/ativar", map[string]any{"codigo": codigoAgora(t, h, seg)})
	expect(t, r, 200)
	var out struct{ Codigos []string }
	r.JSON(&out)
	if len(out.Codigos) != 10 {
		t.Fatalf("códigos de recuperação: %v", out.Codigos)
	}
	return seg, out.Codigos
}

func provaCorpo(p map[string]any, codigo string) map[string]any {
	return map[string]any{"codigo": codigo, "client_id": p["client_id"], "code_challenge": p["code_challenge"]}
}

func lojaDe(t testing.TB, c *client) string {
	t.Helper()
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	return me["loja_atual"].(map[string]any)["id"].(string)
}

func loginPendente(t *testing.T, h *harness, email, senha string) (tipo, desafio string) {
	t.Helper()
	r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": senha})
	expect(t, r, 200)
	m := r.M()
	v, ok := m["verificacao"].(map[string]any)
	if !ok {
		t.Fatalf("esperava a verificação pendente, veio %s", r.Body)
	}
	if tk, _ := m["access_token"].(string); tk != "" {
		t.Fatalf("a senha certa não pode abrir sessão sem o código: %s", r.Body)
	}
	return v["tipo"].(string), v["desafio"].(string)
}

func TestDuasEtapasLigarEntrarERecuperar(t *testing.T) {
	h := setup(t)
	avancar := relogioDe(h)
	c, email := h.empresa("Duas Etapas A")

	var st map[string]any
	c.do("GET", "/v1/auth/2fa", nil).JSON(&st)
	if st["ativada"] != false {
		t.Fatalf("começa desligada: %v", st)
	}
	// sem começar, não há o que confirmar
	expect(t, c.do("POST", "/v1/auth/2fa/ativar", map[string]any{"codigo": "123456"}), 422)

	r := c.do("POST", "/v1/auth/2fa/iniciar", nil)
	expect(t, r, 200)
	seg := r.M()["segredo"].(string)
	// o segredo não fica legível no banco
	var cifrado []byte
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT segredo FROM usuario_2fa`).Scan(&cifrado); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cifrado), seg) || strings.Contains(string(cifrado), "JBSW") {
		t.Fatal("o segredo está em texto claro no banco")
	}
	// código errado: gasta uma tentativa e diz quantas restam
	r = c.do("POST", "/v1/auth/2fa/ativar", map[string]any{"codigo": "000000"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Restam 3 tentativas") {
		t.Fatalf("mensagem do código errado: %s", r.Body)
	}
	// pendente não vale para entrar
	if n := contar(t, h, `SELECT count(*) FROM usuario_2fa WHERE ativada_em IS NOT NULL`); n != 0 {
		t.Fatal("ligou com código errado")
	}
	_ = h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	r = c.do("POST", "/v1/auth/2fa/ativar", map[string]any{"codigo": codigoAgora(t, h, seg)})
	expect(t, r, 200)
	var rec struct{ Codigos []string }
	r.JSON(&rec)
	if len(rec.Codigos) != 10 || !strings.Contains(rec.Codigos[0], "-") {
		t.Fatalf("códigos: %v", rec.Codigos)
	}
	// os códigos de recuperação ficam só como hash
	if n := contar(t, h, `SELECT count(*) FROM usuario_2fa_codigos WHERE hash LIKE '$argon2id$%'`); n != 10 {
		t.Fatalf("hashes argon2id: %d", n)
	}
	c.do("GET", "/v1/auth/2fa", nil).JSON(&st)
	if st["ativada"] != true || st["codigos_restantes"].(float64) != 10 {
		t.Fatalf("estado ligado: %v", st)
	}
	expect(t, c.do("POST", "/v1/auth/2fa/iniciar", nil), 409) // já ligada

	// ENTRAR: a senha certa pede o código
	tipo, desafio := loginPendente(t, h, email, "senha-forte-123")
	if tipo != "codigo" {
		t.Fatalf("tipo %q", tipo)
	}
	anon := h.anon()
	verificar := func(desafio, codigo string) resp {
		return anon.do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": codigo})
	}
	expect(t, verificar(desafio, "111111"), 422)
	// o código que acabou de ligar já foi usado: não vale de novo (uso único por passo)
	expect(t, verificar(desafio, codigoAgora(t, h, seg)), 422)
	// um desafio falso ou um token de acesso não servem
	expect(t, verificar("lixo", "123456"), 401)
	expect(t, verificar(c.token, "123456"), 401)
	avancar(1)
	r = verificar(desafio, codigoAgora(t, h, seg))
	expect(t, r, 200)
	tok := &client{h: h, token: r.M()["access_token"].(string)}
	var me map[string]any
	tok.do("GET", "/v1/auth/me", nil).JSON(&me)
	if me["duas_etapas"] != true {
		t.Fatalf("me: %v", me)
	}
	// o mesmo código não abre outra sessão
	_, d2 := loginPendente(t, h, email, "senha-forte-123")
	expect(t, verificar(d2, codigoAgora(t, h, seg)), 422)

	// CÓDIGO DE RECUPERAÇÃO: minúsculas e sem hífen também valem; cada um vale uma vez
	r = verificar(d2, strings.ToLower(strings.ReplaceAll(rec.Codigos[0], "-", "")))
	expect(t, r, 200)
	if r.M()["recuperacao_restantes"].(float64) != 9 {
		t.Fatalf("restantes: %v", r.M())
	}
	_, d3 := loginPendente(t, h, email, "senha-forte-123")
	expect(t, verificar(d3, rec.Codigos[0]), 422)
	r = verificar(d3, rec.Codigos[1])
	expect(t, r, 200)
	if r.M()["recuperacao_restantes"].(float64) != 8 {
		t.Fatalf("restantes: %v", r.M())
	}
	// gastos num login, os mesmos não valem em outro lugar (desligar)
	expect(t, c.do("POST", "/v1/auth/2fa/desligar", map[string]any{"codigo": rec.Codigos[0]}), 422)

	// LIMITE: muitos códigos errados bloqueiam, mesmo com o código certo
	_, d4 := loginPendente(t, h, email, "senha-forte-123")
	for i := 0; i < 4; i++ { // a recusa de «desligar» logo acima já gastou a primeira das 5; a quinta bloqueia (persistente)
		st := 422
		if i == 3 {
			st = 429
		}
		expect(t, verificar(d4, fmt.Sprintf("00000%d", i)), st)
	}
	avancar(1)
	r = verificar(d4, codigoAgora(t, h, seg))
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("429 sem Retry-After")
	}
	avancar(32) // 16 minutos depois o bloqueio de 15 minutos passou
	_, d5 := loginPendente(t, h, email, "senha-forte-123")
	r = verificar(d5, codigoAgora(t, h, seg))
	expect(t, r, 200)
	c = &client{h: h, token: r.M()["access_token"].(string)} // o token de antes venceu com o relógio andando

	// NOVOS CÓDIGOS: pede um código e invalida os antigos
	avancar(1)
	r = c.do("POST", "/v1/auth/2fa/codigos", map[string]any{"codigo": codigoAgora(t, h, seg)})
	expect(t, r, 200)
	var novos struct{ Codigos []string }
	r.JSON(&novos)
	if len(novos.Codigos) != 10 || novos.Codigos[0] == rec.Codigos[0] {
		t.Fatalf("novos: %v", novos.Codigos)
	}
	_, d6 := loginPendente(t, h, email, "senha-forte-123")
	expect(t, verificar(d6, rec.Codigos[2]), 422) // o antigo, que nunca foi usado, deixou de valer
	avancar(1)
	// DESLIGAR com um código de recuperação
	expect(t, c.do("POST", "/v1/auth/2fa/desligar", map[string]any{"codigo": "999999"}), 422)
	expect(t, c.do("POST", "/v1/auth/2fa/desligar", map[string]any{"codigo": novos.Codigos[0]}), 204)
	if n := contar(t, h, `SELECT count(*) FROM usuario_2fa`) + contar(t, h, `SELECT count(*) FROM usuario_2fa_codigos`); n != 0 {
		t.Fatalf("sobrou rastro depois de desligar: %d", n)
	}
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123"}), 200) // volta ao e-mail e senha
	expect(t, c.do("POST", "/v1/auth/2fa/desligar", map[string]any{"codigo": "123456"}), 409)

	// AUDITORIA
	for _, acao := range []string{"duas_etapas_ligada", "duas_etapas_codigo_recuperacao_usado", "duas_etapas_codigos_novos", "duas_etapas_desligada"} {
		if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = $1`, acao); n == 0 {
			t.Errorf("sem registro de auditoria %q", acao)
		}
	}
	// o código nunca vai para a auditoria
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE dados::text LIKE '%' || $1 || '%'`, rec.Codigos[0]); n != 0 {
		t.Fatal("código de recuperação na auditoria")
	}
}

func TestDuasEtapasQuemNaoLigouEntraComoAntes(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Duas Etapas Sem")
	r := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, r, 200)
	if r.M()["verificacao"] != nil || r.M()["access_token"] == "" {
		t.Fatalf("quem não ligou não pode ver a verificação: %s", r.Body)
	}
	// a rota pública não aceita um token de acesso nem um desafio de outro tipo
	expect(t, h.anon().do("POST", "/v1/auth/2fa/configurar", map[string]any{"desafio": r.M()["access_token"]}), 401)
}

func TestDuasEtapasGrupoExigeNoProximoAcesso(t *testing.T) {
	h := setup(t)
	avancar := relogioDe(h)
	admin, _ := h.empresa("Duas Etapas Grupo")
	gerente := usuarioComLojas(t, h, admin, "Gerentes2fa", gruposAmplos, []string{lojaDe(t, admin)})
	var gerEmail string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.email FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = 'Gerentes2fa'`).Scan(&gerEmail); err != nil {
		t.Fatal(err)
	}
	var grupos []map[string]any
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	var gid string
	var versao any
	for _, g := range grupos {
		if g["nome"] == "Gerentes2fa" {
			gid, versao = g["id"].(string), g["atualizado_em"]
		}
	}
	// um aplicativo conectado pelo OAuth, que a redefinição deve revogar
	pOAuth := oauthPedido(t, gerente)
	expect(t, gerente.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": pOAuth, "loja_id": lojaDe(t, gerente), "permitir": true}), 200)
	// exigir
	r := admin.do("PUT", "/v1/grupos-acesso/"+gid, map[string]any{"nome": "Gerentes2fa", "permissoes": gruposAmplos, "exige_duas_etapas": true, "versao": versao})
	expect(t, r, 200)
	if r.M()["exige_duas_etapas"] != true {
		t.Fatalf("grupo: %s", r.Body)
	}
	// não derruba a sessão aberta
	expect(t, gerente.do("GET", "/v1/auth/me", nil), 200)
	var me map[string]any
	gerente.do("GET", "/v1/auth/me", nil).JSON(&me)
	if me["duas_etapas"] != false || me["duas_etapas_exigida"] != true {
		t.Fatalf("me: %v", me)
	}
	// no próximo acesso, configura antes de entrar
	tipo, desafio := loginPendente(t, h, gerEmail, "senha-do-grupo-123")
	if tipo != "configurar" {
		t.Fatalf("tipo %q", tipo)
	}
	anon := h.anon()
	expect(t, anon.do("POST", "/v1/auth/2fa/verificar", map[string]any{"desafio": desafio, "codigo": "123456"}), 401) // tipo errado
	r = anon.do("POST", "/v1/auth/2fa/configurar", map[string]any{"desafio": desafio})
	expect(t, r, 200)
	seg := r.M()["segredo"].(string)
	r = anon.do("POST", "/v1/auth/2fa/configurar/confirmar?modo=token", map[string]any{"desafio": desafio, "codigo": "000000"})
	expect(t, r, 422)
	r = anon.do("POST", "/v1/auth/2fa/configurar/confirmar?modo=token", map[string]any{"desafio": desafio, "codigo": codigoAgora(t, h, seg)})
	expect(t, r, 200)
	var ok struct {
		AccessToken string   `json:"access_token"`
		Codigos     []string `json:"codigos_recuperacao"`
	}
	r.JSON(&ok)
	if ok.AccessToken == "" || len(ok.Codigos) != 10 {
		t.Fatalf("depois de ligar: %s", r.Body)
	}
	g := &client{h: h, token: ok.AccessToken}
	expect(t, g.do("GET", "/v1/auth/me", nil), 200)
	// grupo que exige não deixa desligar
	avancar(1)
	r = g.do("POST", "/v1/auth/2fa/desligar", map[string]any{"codigo": codigoAgora(t, h, seg)})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Gerentes2fa") {
		t.Fatalf("a recusa diz o grupo: %s", r.Body)
	}
	// a lista de grupos e a visualização mostram quem ligou
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, x := range grupos {
		if x["nome"] == "Gerentes2fa" && (x["exige_duas_etapas"] != true || x["com_duas_etapas"].(float64) != 1 || x["total_usuarios"].(float64) != 1) {
			t.Fatalf("lista: %v", x)
		}
	}
	var det struct {
		Usuarios []struct {
			DuasEtapas       bool `json:"duas_etapas"`
			CodigosRestantes int  `json:"codigos_restantes"`
			ID               string
		}
	}
	admin.do("GET", "/v1/grupos-acesso/"+gid, nil).JSON(&det)
	if len(det.Usuarios) != 1 || !det.Usuarios[0].DuasEtapas || det.Usuarios[0].CodigosRestantes != 10 {
		t.Fatalf("detalhe: %+v", det)
	}
	// salvar sem o campo não mexe na exigência
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, x := range grupos {
		if x["nome"] == "Gerentes2fa" {
			versao = x["atualizado_em"]
		}
	}
	r = admin.do("PUT", "/v1/grupos-acesso/"+gid, map[string]any{"nome": "Gerentes2fa", "permissoes": gruposAmplos, "versao": versao})
	expect(t, r, 200)
	if r.M()["exige_duas_etapas"] != true {
		t.Fatalf("sem o campo a exigência não pode mudar: %s", r.Body)
	}

	// REDEFINIR: só quem tem config.grupos (e poder sobre o usuário)
	gerID := det.Usuarios[0].ID
	semPerm := usuarioComLojas(t, h, admin, "Sem Grupos", []string{"cadastros.clientes.ver"}, []string{lojaDe(t, admin)})
	ehProibido := func(r resp) {
		t.Helper()
		if r.Status != 403 {
			t.Fatalf("esperava 403: %d %s", r.Status, r.Body)
		}
	}
	ehProibido(semPerm.do("POST", "/v1/usuarios/"+gerID+"/2fa/redefinir", nil))
	expect(t, admin.do("POST", "/v1/usuarios/"+gerID+"/2fa/redefinir", nil), 204)
	expect(t, admin.do("POST", "/v1/usuarios/"+gerID+"/2fa/redefinir", nil), 409) // não tem mais
	if n := contar(t, h, `SELECT count(*) FROM oauth_concessoes c JOIN users u ON u.id = c.user_id WHERE u.email = $1 AND c.revoked_at IS NULL`, gerEmail); n != 0 {
		t.Fatalf("aplicativos OAuth ainda conectados depois de redefinir: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = 'duas_etapas_redefinida'`); n != 1 {
		t.Fatalf("auditoria da redefinição: %d", n)
	}
	// sai de todos os aparelhos e liga de novo no próximo acesso
	if n := contar(t, h, `SELECT count(*) FROM refresh_tokens rt JOIN users u ON u.id = rt.user_id WHERE u.email = $1 AND (rt.revoked_at IS NULL OR rt.revoked_at > now())`, gerEmail); n != 0 {
		t.Fatalf("sessões abertas depois de redefinir: %d", n)
	}
	if tipo, _ := loginPendente(t, h, gerEmail, "senha-do-grupo-123"); tipo != "configurar" {
		t.Fatalf("depois de redefinir, tipo %q", tipo)
	}
	// ninguém redefine a própria (para isso há «Desligar»)
	var meAdmin map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&meAdmin)
	expect(t, admin.do("POST", "/v1/usuarios/"+meAdmin["user_id"].(string)+"/2fa/redefinir", nil), 409)

	// dispensar a exigência: quem já ligou continua com o código; quem não ligou volta ao e-mail e senha
	admin.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, x := range grupos {
		if x["nome"] == "Gerentes2fa" {
			versao = x["atualizado_em"]
		}
	}
	expect(t, admin.do("PUT", "/v1/grupos-acesso/"+gid, map[string]any{"nome": "Gerentes2fa", "permissoes": gruposAmplos, "exige_duas_etapas": false, "versao": versao}), 200)
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": gerEmail, "senha": "senha-do-grupo-123"}), 200)
	for _, acao := range []string{"duas_etapas_exigida", "duas_etapas_dispensada"} {
		if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = $1`, acao); n != 1 {
			t.Errorf("auditoria %q: %d", acao, n)
		}
	}
}

func TestDuasEtapasOAuthPedeOCodigo(t *testing.T) {
	h := setup(t)
	avancar := relogioDe(h)
	c, _ := oauthEmpresa(h, "Duas Etapas OAuth")
	p := oauthPedido(t, c)
	var m map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&m)
	loja := m["loja_atual"].(map[string]any)["id"]
	consentir := func(permitir bool, prova string) resp {
		corpo := map[string]any{"pedido": p, "loja_id": loja, "permitir": permitir}
		if prova != "" {
			corpo["prova_2fa"] = prova
		}
		return c.do("POST", "/v1/oauth/consentimento", corpo)
	}
	// sem a verificação ligada, como sempre
	expect(t, consentir(true, ""), 200)

	seg, _ := ligarDuasEtapas(t, h, c)
	// ligada: permitir exige a prova do código; recusar não
	r := consentir(true, "")
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "duas-etapas-necessaria") {
		t.Fatalf("o erro precisa ter o código que a tela reconhece: %s", r.Body)
	}
	expect(t, consentir(false, ""), 200)
	expect(t, consentir(true, "lixo"), 403)
	expect(t, consentir(true, c.token), 403)
	// código errado não dá prova; o certo (de outro passo) dá
	expect(t, c.do("POST", "/v1/auth/2fa/oauth", provaCorpo(p, "000000")), 422)
	avancar(1)
	r = c.do("POST", "/v1/auth/2fa/oauth", provaCorpo(p, codigoAgora(t, h, seg)))
	expect(t, r, 200)
	prova := r.M()["prova"].(string)
	expect(t, consentir(true, prova), 200)

	// a prova é da pessoa: a de outra pessoa não vale
	outra := usuarioComLojas(t, h, c, "Outra Pessoa", gruposAmplos, []string{lojaDe(t, c)})
	var mo map[string]any
	outra.do("GET", "/v1/auth/me", nil).JSON(&mo)
	rr := outra.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": mo["loja_atual"].(map[string]any)["id"], "permitir": true, "prova_2fa": prova})
	expect(t, rr, 200) // quem não ligou não pede prova (a dela é ignorada)
	seg2, _ := ligarDuasEtapas(t, h, outra)
	_ = seg2
	rr = outra.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": mo["loja_atual"].(map[string]any)["id"], "permitir": true, "prova_2fa": prova})
	expect(t, rr, 403)
}

func TestDuasEtapasChaveDeAPIContinuaSemCodigo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Duas Etapas API")
	ligarDuasEtapas(t, h, c)
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	chave := r.M()["chave"].(string)
	s, err := mcpSession(t, h, chave)
	if err != nil {
		t.Fatalf("a chave de API não pode pedir o código: %v", err)
	}
	defer s.Close()
	// e a chave não gerencia a verificação da conta
	k := &client{h: h, token: chave}
	if r := k.do("POST", "/v1/auth/2fa/iniciar", nil); r.Status != 401 && r.Status != 403 {
		t.Fatalf("a chave de API não liga a verificação: %d %s", r.Status, r.Body)
	}
}

func TestIsolamentoDuasEtapas(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Duas Etapas Iso A")
	b, emailB := h.empresa("Duas Etapas Iso B")
	ligarDuasEtapas(t, h, a)
	expect(t, a.do("POST", "/v1/auth/2fa/desligar", map[string]any{"codigo": "000000"}), 422) // grava uma falha e o estado da A
	var st map[string]any
	b.do("GET", "/v1/auth/2fa", nil).JSON(&st)
	if st["ativada"] != false {
		t.Fatal("a empresa B enxerga a verificação da A")
	}
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	for _, tabela := range []string{"usuario_2fa", "usuario_2fa_codigos", "usuario_2fa_estado", "usuario_2fa_falhas"} {
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("RLS: a empresa B enxerga %d linha(s) de %s da A", n, tabela)
			}
			return nil
		})
	}
	var userA string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM users WHERE tenant_id=$1 LIMIT 1`, tA).Scan(&userA); err != nil {
		t.Fatal(err)
	}
	// WITH CHECK da policy e FK composta: a B não grava com o tenant da A, nem a A com um usuário da B
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO usuario_2fa_codigos (id, tenant_id, user_id, hash) VALUES (gen_random_uuid(), $1, $2, 'x')`, tA, userA); err == nil {
			return fmt.Errorf("a empresa B gravou com o tenant da A")
		}
		return nil
	})
	var userB string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM users WHERE tenant_id=$1 LIMIT 1`, tB).Scan(&userB); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM usuario_2fa_falhas WHERE tenant_id = $1`, tA); n == 0 {
		t.Fatal("o teste precisa de linhas da A nas tabelas novas para provar o RLS")
	}
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO usuario_2fa_falhas (id, tenant_id, user_id, em) VALUES (gen_random_uuid(), $1, $2, now())`, tA, userA); err == nil {
			return fmt.Errorf("a empresa B gravou uma falha com o tenant da A")
		}
		return nil
	})
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO usuario_2fa_falhas (id, tenant_id, user_id, em) VALUES (gen_random_uuid(), $1, $2, now())`, tA, userB); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("a FK composta deveria barrar a falha de um usuário de outra empresa: %v", err)
	}
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO usuario_2fa_codigos (id, tenant_id, user_id, hash) VALUES (gen_random_uuid(), $1, $2, 'x')`, tA, userB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("a FK composta deveria barrar um usuário de outra empresa: %v", err)
	}
}

func TestDuasEtapasDesafioPerdeAValidade(t *testing.T) {
	h := setup(t)
	avancar := relogioDe(h)
	c, email := h.empresa("Duas Etapas Desafio")
	seg, rec := ligarDuasEtapas(t, h, c)
	verificar := func(desafio, codigo string) resp {
		return h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": codigo})
	}

	// M1: trocar a senha depois da senha certa invalida o desafio
	_, d1 := loginPendente(t, h, email, "senha-forte-123")
	expect(t, c.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "senha-nova-456"}), 204)
	avancar(1)
	expect(t, verificar(d1, codigoAgora(t, h, seg)), 401)

	// M1: sessão revogada depois da emissão também invalida (a rotação de outro aparelho não conta)
	_, d2 := loginPendente(t, h, email, "senha-nova-456")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET revoked_at = clock_timestamp() + interval '1 minute' WHERE user_id = (SELECT id FROM users WHERE email = $1) AND rotated_at IS NULL`, email); err != nil {
		t.Fatal(err)
	}
	avancar(1)
	expect(t, verificar(d2, codigoAgora(t, h, seg)), 401)
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM refresh_tokens WHERE user_id = (SELECT id FROM users WHERE email = $1)`, email); err != nil {
		t.Fatal(err)
	}

	// L3: o desafio vale uma vez só
	_, d3 := loginPendente(t, h, email, "senha-nova-456")
	avancar(1)
	expect(t, verificar(d3, codigoAgora(t, h, seg)), 200)
	expect(t, verificar(d3, rec[0]), 401)
}

func TestDuasEtapasProvaOAuthAmarradaEUsoUnico(t *testing.T) {
	h := setup(t)
	avancar := relogioDe(h)
	c, _ := oauthEmpresa(h, "Duas Etapas Prova")
	seg, _ := ligarDuasEtapas(t, h, c)
	p1, p2 := oauthPedido(t, c), oauthPedido(t, c)
	loja := lojaDe(t, c)
	consentir := func(p map[string]any, prova string) resp {
		return c.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": loja, "permitir": true, "prova_2fa": prova})
	}
	avancar(1)
	r := c.do("POST", "/v1/auth/2fa/oauth", provaCorpo(p1, codigoAgora(t, h, seg)))
	expect(t, r, 200)
	prova := r.M()["prova"].(string)
	expect(t, consentir(p2, prova), 403) // L4: de outro aplicativo (e outro PKCE) não vale
	expect(t, consentir(p1, prova), 200)
	expect(t, consentir(p1, prova), 403) // L4: uso único
}

func TestDuasEtapasBloqueioPersistente(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteLoginEmail = 100000 })
	avancar := relogioDe(h)
	admin, adminEmail := h.empresa("Duas Etapas Bloqueio")
	b := usuarioComLojas(t, h, admin, "Bloqueio2fa", gruposAmplos, []string{lojaDe(t, admin)})
	var email string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.email FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = 'Bloqueio2fa'`).Scan(&email); err != nil {
		t.Fatal(err)
	}
	var meB map[string]any
	b.do("GET", "/v1/auth/me", nil).JSON(&meB)
	idB := meB["user_id"].(string)
	seg, _ := ligarDuasEtapas(t, h, b)
	h.app.IAM.LimitarDoisFatores(100000) // só o banco segura daqui em diante
	verificar := func(desafio, codigo string) resp {
		return h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": codigo})
	}
	errar := func() int {
		_, d := loginPendente(t, h, email, "senha-do-grupo-123")
		return verificar(d, "000000").Status
	}
	// 4 erros, um acerto (zera só a janela curta), mais 4 erros: nada bloqueia
	for i := 0; i < 4; i++ {
		if st := errar(); st != 422 {
			t.Fatalf("erro %d: %d", i+1, st)
		}
	}
	avancar(1)
	_, d := loginPendente(t, h, email, "senha-do-grupo-123")
	expect(t, verificar(d, codigoAgora(t, h, seg)), 200)
	for i := 0; i < 4; i++ {
		if st := errar(); st != 422 {
			t.Fatalf("erro %d depois do acerto: %d", i+5, st)
		}
	}
	// o 5º da janela curta (9º em 24 h) bloqueia 15 minutos, avisa por e-mail e audita
	if st := errar(); st != 429 {
		t.Fatalf("esperava o bloqueio: %d", st)
	}
	avisos := func() int {
		n := 0
		for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
			if m.Para == email && strings.Contains(m.Assunto, "código errado") {
				n++
			}
		}
		return n
	}
	if avisos() != 1 || contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = 'duas_etapas_bloqueada'`) != 1 {
		t.Fatalf("e-mail e auditoria do bloqueio: %d", avisos())
	}
	// com o código certo, mas bloqueado; e uma «instância nova» (limitador de memória zerado) continua bloqueada: está no banco
	avancar(1)
	_, d = loginPendente(t, h, email, "senha-do-grupo-123")
	expect(t, verificar(d, codigoAgora(t, h, seg)), 429)
	h.app.IAM.LimitarDoisFatores(100000)
	_, d = loginPendente(t, h, email, "senha-do-grupo-123")
	expect(t, verificar(d, codigoAgora(t, h, seg)), 429)
	// os erros em 24 h acumulam, mesmo com tempo entre eles, até travar
	travou := false
	for i := 0; i < 20 && !travou; i++ {
		avancar(122) // mais de 1 h: passa qualquer bloqueio temporário
		travou = errar() == 403
	}
	if !travou {
		t.Fatal("20 erros em 24 h deveriam travar")
	}
	if contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = 'duas_etapas_travada'`) != 1 {
		t.Fatal("sem auditoria da trava")
	}
	avancar(122)
	_, d = loginPendente(t, h, email, "senha-do-grupo-123")
	expect(t, verificar(d, codigoAgora(t, h, seg)), 403) // travada: nem com o código certo
	// recuperar a SENHA tira o bloqueio, mas os erros de 24 h ficam: o teto continua valendo
	antes := len(mensagensPara(h, email))
	expect(t, pedirLink(h, email), 200)
	tok := tokenDoEmail(t, h, email, antes+1)
	expect(t, redefinir(h, tok, "senha-nova-789"), 204)
	if n := contar(t, h, `SELECT count(*) FROM usuario_2fa_falhas WHERE user_id = $1`, idB); n < 20 {
		t.Fatalf("a redefinição da senha apagou os erros (%d)", n)
	}
	avancar(2)
	_, d = loginPendente(t, h, email, "senha-nova-789")
	expect(t, verificar(d, codigoAgora(t, h, seg)), 200) // destravou
	_, d = loginPendente(t, h, email, "senha-nova-789")
	expect(t, verificar(d, "000000"), 403) // mas o primeiro erro já passa do teto de 24 h e trava de novo
	// quem administra os grupos redefine a VERIFICAÇÃO: apaga tudo, e a pessoa volta ao e-mail e senha
	admin = login(t, h, adminEmail, "senha-forte-123")
	expect(t, admin.do("POST", "/v1/usuarios/"+idB+"/2fa/redefinir", nil), 204)
	if n := contar(t, h, `SELECT count(*) FROM usuario_2fa_falhas WHERE user_id = $1`, idB); n != 0 {
		t.Fatalf("a redefinição da verificação deveria apagar os erros: %d", n)
	}
	expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-nova-789"}), 200)
}

func TestDuasEtapasErrosSimultaneosDisparamUmaVez(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteLoginEmail = 100000 })
	relogioDe(h)
	admin, _ := h.empresa("Duas Etapas Simultaneo")
	b := usuarioComLojas(t, h, admin, "Simultaneo2fa", gruposAmplos, []string{lojaDe(t, admin)})
	var email string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.email FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = 'Simultaneo2fa'`).Scan(&email); err != nil {
		t.Fatal(err)
	}
	ligarDuasEtapas(t, h, b)
	h.app.IAM.LimitarDoisFatores(100000)
	_, d := loginPendente(t, h, email, "senha-do-grupo-123")
	var wg sync.WaitGroup
	for i := 0; i < 14; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": d, "codigo": "000000"})
		}()
	}
	wg.Wait()
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE acao = 'duas_etapas_bloqueada'`); n != 1 {
		t.Fatalf("a auditoria do bloqueio deveria disparar uma vez: %d", n)
	}
	n := 0
	for _, m := range mensagensPara(h, email) {
		if strings.Contains(m.Assunto, "código errado") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("o e-mail do bloqueio deveria sair uma vez: %d", n)
	}
	if f := contar(t, h, `SELECT count(*) FROM usuario_2fa_falhas`); f != 5 {
		t.Fatalf("só os 5 erros até o bloqueio contam: %d", f)
	}
}
