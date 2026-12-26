package app_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"

	"nitrous/api/internal/platform/config"
)

// console-55: passkey (WebAuthn) do console do dono. O autenticador virtual abaixo faz o papel do navegador e do aparelho, com as
// bandeiras, a origem e o contador à mão para os casos de recusa.

const origemPK = "http://localhost:5174" // sem NITROUS_CONSOLE_HOST (testes) só vale a origem da própria máquina

const (
	flagPresente   = 0x01
	flagVerificado = 0x04
	flagCopiavel   = 0x08 // BE: a passkey pode ser sincronizada
	flagCopiada    = 0x10 // BS: está sincronizada
	flagCredencial = 0x40
)

type autenticador struct {
	chave        *ecdsa.PrivateKey
	id           []byte
	usuario      []byte
	contador     uint32
	origem       string
	semVerific   bool // o aparelho não conferiu PIN nem biometria
	sincronizada bool // passkey da nuvem (iCloud, Google): bandeiras BE/BS e contador sempre 0
}

func novoAutenticador(t *testing.T) *autenticador {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	if _, err := rand.Read(id); err != nil {
		t.Fatal(err)
	}
	return &autenticador{chave: k, id: id, origem: origemPK}
}

var b64u = base64.RawURLEncoding.EncodeToString

func (a *autenticador) clientData(tipo, desafio string) []byte {
	b, _ := json.Marshal(map[string]any{"type": tipo, "challenge": desafio, "origin": a.origem, "crossOrigin": false})
	return b
}

func (a *autenticador) authData(rpID string, extra byte) []byte {
	h := sha256.Sum256([]byte(rpID))
	f := byte(flagPresente) | extra
	if !a.semVerific {
		f |= flagVerificado
	}
	if a.sincronizada {
		f |= flagCopiavel | flagCopiada
	}
	out := append(append([]byte{}, h[:]...), f)
	return binary.BigEndian.AppendUint32(out, a.contador)
}

// criar responde ao navigator.credentials.create.
func (a *autenticador) criar(t *testing.T, opcoes map[string]any) map[string]any {
	t.Helper()
	rp := opcoes["rp"].(map[string]any)["id"].(string)
	uid, err := base64.RawURLEncoding.DecodeString(opcoes["user"].(map[string]any)["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	a.usuario = uid
	ponto, err := a.chave.PublicKey.Bytes() // 0x04 || X || Y
	if err != nil {
		t.Fatal(err)
	}
	cose, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: ponto[1:33], -3: ponto[33:]})
	if err != nil {
		t.Fatal(err)
	}
	dados := a.authData(rp, flagCredencial)
	dados = append(dados, make([]byte, 16)...) // AAGUID zerado
	dados = binary.BigEndian.AppendUint16(dados, uint16(len(a.id)))
	dados = append(append(dados, a.id...), cose...)
	obj, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": dados})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"id": b64u(a.id), "rawId": b64u(a.id), "type": "public-key", "clientExtensionResults": map[string]any{},
		"response": map[string]any{"clientDataJSON": b64u(a.clientData("webauthn.create", opcoes["challenge"].(string))), "attestationObject": b64u(obj)}}
}

// assinar responde ao navigator.credentials.get; o contador anda a cada uso.
func (a *autenticador) assinar(t *testing.T, opcoes map[string]any) map[string]any {
	t.Helper()
	if !a.sincronizada {
		a.contador++
	}
	dados := a.authData(opcoes["rpId"].(string), 0)
	cd := a.clientData("webauthn.get", opcoes["challenge"].(string))
	h := sha256.Sum256(cd)
	soma := sha256.Sum256(append(append([]byte{}, dados...), h[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.chave, soma[:])
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"id": b64u(a.id), "rawId": b64u(a.id), "type": "public-key", "clientExtensionResults": map[string]any{},
		"response": map[string]any{"clientDataJSON": b64u(cd), "authenticatorData": b64u(dados), "signature": b64u(sig), "userHandle": b64u(a.usuario)}}
}

// ---------- apoio ----------

func setupPasskey(t *testing.T, ajustes ...func(*config.Config)) *harness {
	t.Helper()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		for _, a := range ajustes {
			a(c)
		}
	})
	limpar := func() {
		if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM plataforma_config WHERE chave = 'passkey_ligada'`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_passkeys, plataforma_passkey_desafios`); err != nil {
		t.Fatal(err)
	}
	limpar()
	t.Cleanup(limpar)
	return h
}

// de chama a API como o navegador no console: com a origem (e, quando dado, o Host).
func de(t *testing.T, c *client, host, origem, metodo, caminho string, corpo any) resp {
	t.Helper()
	var rd io.Reader
	if corpo != nil {
		b, _ := json.Marshal(corpo)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(metodo, c.h.srv.URL+caminho, rd)
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("Origin", origem)
	if host != "" {
		req.Host = host
	}
	return c.send(req)
}

func nav(t *testing.T, c *client, metodo, caminho string, corpo any) resp {
	t.Helper()
	return de(t, c, "", origemPK, metodo, caminho, corpo)
}

// codigoNovo libera o passo já usado e devolve o código de agora (cada código vale uma vez).
func codigoNovo(t *testing.T, h *harness, segredo string) string {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE usuario_2fa SET ultimo_passo = 0`); err != nil {
		t.Fatal(err)
	}
	return codigoAgora(t, h, segredo)
}

type donoPK struct {
	*client
	segredo      string
	recuperacoes []string
}

func novoDonoPK(t *testing.T, h *harness) donoPK {
	t.Helper()
	c := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	seg, rec := ligarDuasEtapas(t, h, c)
	return donoPK{client: c, segredo: seg, recuperacoes: rec}
}

func ligarPasskey(t *testing.T, h *harness, d donoPK) {
	t.Helper()
	r := d.do("PUT", "/v1/plataforma/passkeys/chave", map[string]any{"ligada": true, "motivo": "quero entrar com passkey", "codigo": codigoNovo(t, h, d.segredo)})
	expect(t, r, 200)
	if r.M()["ligada"] != true {
		t.Fatalf("ligar: %s", r.Body)
	}
}

func desafioDe(t *testing.T, r resp) (string, map[string]any) {
	t.Helper()
	expect(t, r, 200)
	var d struct {
		ID     string         `json:"desafio_id"`
		Opcoes map[string]any `json:"opcoes"`
	}
	r.JSON(&d)
	return d.ID, d.Opcoes
}

func registrarPasskey(t *testing.T, h *harness, d donoPK, a *autenticador, nome string) string {
	t.Helper()
	id, op := desafioDe(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": nome, "codigo": codigoNovo(t, h, d.segredo)}))
	r := nav(t, d.client, "POST", "/v1/plataforma/passkeys", map[string]any{"desafio_id": id, "credencial": a.criar(t, op)})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// rotaEntrarPK conclui a entrada.
const rotaEntrarPK = "/v1/auth/passkey/entrar"

func entrarCom(t *testing.T, h *harness, a *autenticador) resp {
	t.Helper()
	return entrarPor(t, h, a, "")
}

// entrarPor entra com a passkey por um navegador com o identificador de aparelho dado (o cookie do PERM-20).
func entrarPor(t *testing.T, h *harness, a *autenticador, aparelho string) resp {
	t.Helper()
	id, op := desafioDe(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil))
	b, _ := json.Marshal(map[string]any{"desafio_id": id, "credencial": a.assinar(t, op)})
	req, _ := http.NewRequest("POST", h.srv.URL+rotaEntrarPK, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origemPK)
	req.Header.Set("User-Agent", uaChromeAndroid)
	if aparelho != "" {
		req.AddCookie(&http.Cookie{Name: "nitrous_aparelho", Value: aparelho})
	}
	return h.anon().send(req)
}

func auditados(t *testing.T, h *harness, acao string) (n int) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = $1`, acao).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// ---------- testes ----------

func TestPlataformaPasskeyDesligadaPorPadrao(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	outro, _ := h.empresa("Empresa Comum")

	r := h.anon().do("GET", "/v1/plataforma/passkey", nil)
	expect(t, r, 200)
	if r.M()["ligada"] != false {
		t.Fatalf("nasce desligada: %s", r.Body)
	}
	// as rotas de entrada não existem enquanto desligada
	expect(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil), 404)
	expect(t, nav(t, h.anon(), "POST", rotaEntrarPK, map[string]any{"desafio_id": "00000000-0000-0000-0000-000000000001", "credencial": map[string]any{}}), 404)
	// nem o dono registra, mesmo com o código certo
	r = nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "Celular", "codigo": codigoNovo(t, h, d.segredo)})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "passkey-desligada") {
		t.Fatalf("desligada: %s", r.Body)
	}
	r = d.do("GET", "/v1/plataforma/passkeys", nil)
	expect(t, r, 200)
	if r.M()["ligada"] != false || r.M()["disponivel"] != true || len(r.M()["itens"].([]any)) != 0 {
		t.Fatalf("lista: %s", r.Body)
	}
	// só o dono
	expect(t, h.anon().do("GET", "/v1/plataforma/passkeys", nil), 401)
	expect(t, outro.do("GET", "/v1/plataforma/passkeys", nil), 404)
	expect(t, outro.do("PUT", "/v1/plataforma/passkeys/chave", map[string]any{"ligada": true, "motivo": "quem não é dono tentando", "codigo": "123456"}), 404)
	expect(t, nav(t, outro, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "x", "codigo": "123456"}), 404)
	// ligar pede o código do aplicativo
	for _, cod := range []string{"", "000000", d.recuperacoes[0]} {
		expect(t, d.do("PUT", "/v1/plataforma/passkeys/chave", map[string]any{"ligada": true, "motivo": "quero entrar com passkey", "codigo": cod}), 422)
	}
	expect(t, d.do("PUT", "/v1/plataforma/passkeys/chave", map[string]any{"ligada": true, "motivo": "curto", "codigo": codigoNovo(t, h, d.segredo)}), 422)
	if h.anon().do("GET", "/v1/plataforma/passkey", nil).M()["ligada"] != false {
		t.Fatal("não podia ter ligado")
	}
}

func TestPlataformaPasskeyRegistrarEntrarERemover(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)
	a := novoAutenticador(t)
	pid := registrarPasskey(t, h, d, a, "Celular do dono")

	r := d.do("GET", "/v1/plataforma/passkeys", nil)
	expect(t, r, 200)
	itens := r.M()["itens"].([]any)
	if len(itens) != 1 || itens[0].(map[string]any)["nome"] != "Celular do dono" || itens[0].(map[string]any)["usada_em"] != nil {
		t.Fatalf("lista: %s", r.Body)
	}
	// o registro pede verificação do usuário e passkey descobrível
	_, op := desafioDe(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "outra", "codigo": codigoNovo(t, h, d.segredo)}))
	sel := op["authenticatorSelection"].(map[string]any)
	if sel["userVerification"] != "required" || sel["residentKey"] != "required" || len(op["excludeCredentials"].([]any)) != 1 {
		t.Fatalf("opções de registro: %v", op)
	}

	// entra só com a passkey: sessão nova, com cookie de renovação, e o console abre
	r = entrarCom(t, h, a)
	expect(t, r, 200)
	if !strings.Contains(r.Header.Get("Set-Cookie"), "nitrous_refresh=") || r.M()["refresh_token"] != nil {
		t.Fatalf("o refresh token só vai no cookie: %v %s", r.Header, r.Body)
	}
	novo := &client{h: h, token: r.M()["access_token"].(string)}
	expect(t, novo.do("GET", "/v1/plataforma/eu", nil), 200)
	if d.do("GET", "/v1/plataforma/passkeys", nil).M()["itens"].([]any)[0].(map[string]any)["usada_em"] == nil {
		t.Fatal("faltou o último uso")
	}
	// segunda entrada: o contador guardado andou
	expect(t, entrarCom(t, h, a), 200)
	for acao, n := range map[string]int{"passkey.ligar": 1, "passkey.registrar": 1, "passkey.entrar": 2} {
		if got := auditados(t, h, acao); got != n {
			t.Fatalf("auditoria %s: %d", acao, got)
		}
	}

	// remover pede motivo; e a passkey de outro dono não é minha
	expect(t, d.do("POST", "/v1/plataforma/passkeys/"+pid+"/apagar", map[string]any{"motivo": "curto"}), 422)
	expect(t, d.do("POST", "/v1/plataforma/passkeys/00000000-0000-0000-0000-000000000001/apagar", map[string]any{"motivo": "celular que eu perdi"}), 404)
	expect(t, d.do("POST", "/v1/plataforma/passkeys/"+pid+"/apagar", map[string]any{"motivo": "celular que eu perdi"}), 204)
	expect(t, entrarCom(t, h, a), 401)
	if auditados(t, h, "passkey.remover") != 1 {
		t.Fatal("faltou a auditoria da remoção")
	}
	// perder a passkey não tranca: senha e código do aplicativo (ou de recuperação) continuam valendo
	_, desafio := loginPendente(t, h, emailDono, "senha-forte-123")
	expect(t, h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": d.recuperacoes[0]}), 200)
	_, desafio = loginPendente(t, h, emailDono, "senha-forte-123")
	expect(t, h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": codigoNovo(t, h, d.segredo)}), 200)

	// desligar tira a entrada, sem pedir código
	expect(t, d.do("PUT", "/v1/plataforma/passkeys/chave", map[string]any{"ligada": false, "motivo": "voltar ao aplicativo"}), 200)
	expect(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil), 404)
}

func TestPlataformaPasskeySessaoRoubadaNaoRegistra(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)
	// «sessão roubada»: quem tem o token mas não o aplicativo
	for _, cod := range []string{"000000", d.recuperacoes[0]} {
		expect(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "do ladrão", "codigo": cod}), 422)
	}
	// o código já usado não vale de novo
	cod := codigoNovo(t, h, d.segredo)
	id, op := desafioDe(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "Celular", "codigo": cod}))
	expect(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "de novo", "codigo": cod}), 422)

	// outra sessão do mesmo dono não conclui o desafio aberto por esta
	_, desafio := loginPendente(t, h, emailDono, "senha-forte-123")
	r := h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": codigoNovo(t, h, d.segredo)})
	expect(t, r, 200)
	outra := &client{h: h, token: r.M()["access_token"].(string)}
	a := novoAutenticador(t)
	credencial := a.criar(t, op)
	expect(t, nav(t, outra, "POST", "/v1/plataforma/passkeys", map[string]any{"desafio_id": id, "credencial": credencial}), 409)
	// e a tentativa gastou o desafio
	expect(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys", map[string]any{"desafio_id": id, "credencial": credencial}), 409)
	// desafio inventado
	expect(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys", map[string]any{"desafio_id": "00000000-0000-0000-0000-000000000001", "credencial": credencial}), 409)
	if n := len(d.do("GET", "/v1/plataforma/passkeys", nil).M()["itens"].([]any)); n != 0 {
		t.Fatalf("nada podia ter sido registrado: %d", n)
	}
}

func TestPlataformaPasskeyRecusas(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)

	// registro: sem verificação do usuário e origem errada
	for nome, ajuste := range map[string]func(*autenticador){
		"sem verificação": func(a *autenticador) { a.semVerific = true },
		"outra origem":    func(a *autenticador) { a.origem = "https://console.falso.example" },
	} {
		a := novoAutenticador(t)
		ajuste(a)
		id, op := desafioDe(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": nome, "codigo": codigoNovo(t, h, d.segredo)}))
		if r := nav(t, d.client, "POST", "/v1/plataforma/passkeys", map[string]any{"desafio_id": id, "credencial": a.criar(t, op)}); r.Status != 422 {
			t.Fatalf("%s: %d %s", nome, r.Status, r.Body)
		}
	}
	// sem NITROUS_CONSOLE_HOST só a própria máquina serve de origem
	expect(t, de(t, h.anon(), "", "https://console.falso.example", "POST", "/v1/plataforma/passkey/entrar/iniciar", nil), 409)

	a := novoAutenticador(t)
	registrarPasskey(t, h, d, a, "Chave")
	recusada := func(caso string, r resp) {
		t.Helper()
		// o cookie do aparelho pode vir (como no login com senha); o da sessão, nunca
		if r.Status != 401 || !strings.Contains(string(r.Body), "Não foi possível entrar com a passkey") || strings.Contains(strings.Join(r.Header.Values("Set-Cookie"), " "), "nitrous_refresh") {
			t.Fatalf("%s: %d %s", caso, r.Status, r.Body)
		}
	}
	a.semVerific = true
	recusada("sem verificação", entrarCom(t, h, a))
	a.semVerific = false
	a.origem = "https://console.falso.example"
	recusada("outra origem", entrarCom(t, h, a))
	a.origem = origemPK

	// desafio de uso único: a mesma resposta não entra duas vezes
	id, op := desafioDe(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil))
	corpo := map[string]any{"desafio_id": id, "credencial": a.assinar(t, op)}
	expect(t, nav(t, h.anon(), "POST", rotaEntrarPK, corpo), 200)
	recusada("repetida", nav(t, h.anon(), "POST", rotaEntrarPK, corpo))
	// resposta assinada para um desafio e apresentada em outro
	_, op1 := desafioDe(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil))
	id2, _ := desafioDe(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil))
	recusada("desafio trocado", nav(t, h.anon(), "POST", rotaEntrarPK, map[string]any{"desafio_id": id2, "credencial": a.assinar(t, op1)}))

	// contador que não anda: possível cópia da chave
	a.contador = 0
	recusada("contador", entrarCom(t, h, a))
	if auditados(t, h, "passkey.contador_suspeito") != 1 {
		t.Fatal("faltou a auditoria do contador")
	}
	a.contador = 100
	expect(t, entrarCom(t, h, a), 200)

	// desafio vencido
	id, op = desafioDe(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil))
	h.app.Plataforma.Now = func() time.Time { return time.Now().Add(6 * time.Minute) }
	recusada("vencido", nav(t, h.anon(), "POST", rotaEntrarPK, map[string]any{"desafio_id": id, "credencial": a.assinar(t, op)}))
	h.app.Plataforma.Now = time.Now

	// conta desativada ou sem a verificação em duas etapas: a passkey sozinha não entra
	sql := func(q string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), q, emailDono); err != nil {
			t.Fatal(err)
		}
	}
	sql(`UPDATE users SET ativo = false WHERE email = $1`)
	recusada("desativada", entrarCom(t, h, a))
	sql(`UPDATE users SET ativo = true WHERE email = $1`)
	sql(`DELETE FROM usuario_2fa WHERE user_id = (SELECT id FROM users WHERE email = $1)`)
	recusada("sem duas etapas", entrarCom(t, h, a))
}

// Com NITROUS_CONSOLE_HOST, o RP ID é o host e a única origem é https://host, diga a requisição o que disser.
func TestPlataformaPasskeyNoHostDoConsole(t *testing.T) {
	const host, origem = "console.nitrous.test", "https://console.nitrous.test"
	h := setupPasskey(t, func(c *config.Config) { c.Console.Host = host })
	d := novoDonoPK(t, h)
	r := de(t, d.client, host, origem, "PUT", "/v1/plataforma/passkeys/chave", map[string]any{"ligada": true, "motivo": "quero entrar com passkey", "codigo": codigoNovo(t, h, d.segredo)})
	expect(t, r, 200)

	// fora do host do console as rotas não existem
	expect(t, nav(t, h.anon(), "GET", "/v1/plataforma/passkey", nil), 404)
	expect(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil), 404)
	// a conclusão fica sob /v1/auth (cookie do aparelho) e segue só no host do console
	expect(t, nav(t, h.anon(), "POST", rotaEntrarPK, map[string]any{"desafio_id": "00000000-0000-0000-0000-000000000001", "credencial": map[string]any{}}), 404)

	a := novoAutenticador(t)
	a.origem = origem
	id, op := desafioDe(t, de(t, d.client, host, origem, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "Chave", "codigo": codigoNovo(t, h, d.segredo)}))
	if op["rp"].(map[string]any)["id"] != host {
		t.Fatalf("RP ID: %v", op["rp"])
	}
	expect(t, de(t, d.client, host, origem, "POST", "/v1/plataforma/passkeys", map[string]any{"desafio_id": id, "credencial": a.criar(t, op)}), 201)

	entrar := func() resp {
		id, op := desafioDe(t, de(t, h.anon(), host, origemPK, "POST", "/v1/plataforma/passkey/entrar/iniciar", nil))
		return de(t, h.anon(), host, origemPK, "POST", rotaEntrarPK, map[string]any{"desafio_id": id, "credencial": a.assinar(t, op)})
	}
	expect(t, entrar(), 200)
	a.origem = origemPK
	expect(t, entrar(), 401)
}

func TestPlataformaPasskeyLimitePorIP(t *testing.T) {
	h := setupPasskey(t, func(c *config.Config) { c.LimiteIPPorMin = 3 })
	for i := 0; i < 3; i++ {
		expect(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil), 404)
	}
	expect(t, nav(t, h.anon(), "POST", "/v1/plataforma/passkey/entrar/iniciar", nil), 429)
	// o mesmo teto vale para a conclusão, na outra rota
	expect(t, nav(t, h.anon(), "POST", rotaEntrarPK, map[string]any{"desafio_id": "00000000-0000-0000-0000-000000000001", "credencial": map[string]any{}}), 429)
}
