package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// console-55, revisão de segurança: a passkey não sobrevive à troca de senha nem à verificação em duas etapas refeita, respeita o
// aparelho bloqueado, só é auditada como entrada quando a sessão abre, avisa por e-mail e pode ser removida junto com as sessões.

func sqlPK(t *testing.T, h *harness, q string, args ...any) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func passkeysDe(t *testing.T, c *client) []map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/plataforma/passkeys", nil)
	expect(t, r, 200)
	var out struct{ Itens []map[string]any }
	r.JSON(&out)
	return out.Itens
}

// entrarDeNovo abre uma sessão nova do dono pelo caminho de sempre: senha e código do aplicativo.
func entrarDeNovo(t *testing.T, h *harness, senha, segredo string) *client {
	t.Helper()
	_, desafio := loginPendente(t, h, emailDono, senha)
	r := h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": desafio, "codigo": codigoNovo(t, h, segredo)})
	expect(t, r, 200)
	return &client{h: h, token: r.M()["access_token"].(string)}
}

func revogadaPor(t *testing.T, itens []map[string]any, motivo string) {
	t.Helper()
	if len(itens) != 1 || itens[0]["revogada_em"] == nil || itens[0]["revogada_motivo"] != motivo {
		t.Fatalf("esperava a passkey revogada por %q: %v", motivo, itens)
	}
}

func TestPlataformaPasskeySenhaTrocadaRevoga(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)
	a := novoAutenticador(t)
	registrarPasskey(t, h, d, a, "Celular")
	expect(t, entrarCom(t, h, a), 200)

	expect(t, d.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "senha-nova-456"}), 204)
	expect(t, entrarCom(t, h, a), 401)
	// o dono não fica trancado: senha e código continuam; a passkey aparece revogada, com o motivo, e tem de ser registrada de novo
	d.client = entrarDeNovo(t, h, "senha-nova-456", d.segredo)
	revogadaPor(t, passkeysDe(t, d.client), "senha")
	if n := auditados(t, h, "passkey.revogar"); n != 1 {
		t.Fatalf("auditoria da revogação: %d", n)
	}
	nova := novoAutenticador(t)
	registrarPasskey(t, h, d, nova, "Celular de novo")
	expect(t, entrarCom(t, h, nova), 200)
	expect(t, entrarCom(t, h, a), 401)

	// o registro que estava aberto quando a senha mudou não se conclui
	id, op := desafioDe(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "Pendente", "codigo": codigoNovo(t, h, d.segredo)}))
	sqlPK(t, h, `UPDATE users SET senha_hash = senha_hash || 'x' WHERE email = $1`, emailDono)
	expect(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys", map[string]any{"desafio_id": id, "credencial": novoAutenticador(t).criar(t, op)}), 409)
}

func TestPlataformaPasskeyDuasEtapasRefeitasRevoga(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)
	a := novoAutenticador(t)
	registrarPasskey(t, h, d, a, "Celular")

	expect(t, d.do("POST", "/v1/auth/2fa/desligar", map[string]any{"codigo": d.recuperacoes[0]}), 204)
	expect(t, entrarCom(t, h, a), 401)
	d.segredo, d.recuperacoes = ligarDuasEtapas(t, h, d.client)
	expect(t, entrarCom(t, h, a), 401)
	revogadaPor(t, passkeysDe(t, d.client), "duas-etapas")

	// zerada por fora (administrador) e ligada de novo entre duas entradas: também não volta
	b := novoAutenticador(t)
	registrarPasskey(t, h, d, b, "Chave")
	sqlPK(t, h, `UPDATE usuario_2fa SET ativada_em = ativada_em + interval '1 minute' WHERE user_id = (SELECT id FROM users WHERE email = $1)`, emailDono)
	expect(t, entrarCom(t, h, b), 401)
}

func TestPlataformaPasskeyAparelhoBloqueado(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)
	a := novoAutenticador(t)
	registrarPasskey(t, h, d, a, "Celular")

	aparelho := cookieAparelho("passkey")
	expect(t, entrarPor(t, h, a, aparelho), 200)
	// a sessão leva o aparelho, com o rótulo de sempre
	if n := contar(t, h, `SELECT count(*) FROM refresh_tokens r JOIN sessoes_aparelhos s ON s.id = r.aparelho_id
		WHERE s.impressao = sha256(convert_to('web|' || $1::text, 'UTF8')) AND s.rotulo IS NOT NULL`, aparelho); n != 1 {
		t.Fatalf("a sessão da passkey ficou sem aparelho: %d", n)
	}
	sqlPK(t, h, `UPDATE sessoes_aparelhos SET bloqueado_em = now() WHERE impressao = sha256(convert_to('web|' || $1::text, 'UTF8'))`, aparelho)
	r := entrarPor(t, h, a, aparelho)
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "aparelho-bloqueado") || strings.Contains(strings.Join(r.Header.Values("Set-Cookie"), " "), "nitrous_refresh") {
		t.Fatalf("recusa do aparelho bloqueado: %s %v", r.Body, r.Header.Values("Set-Cookie"))
	}
	// só a entrada que abriu a sessão é «entrar»; a recusada tem registro próprio
	if ok, nao := auditados(t, h, "passkey.entrar"), auditados(t, h, "passkey.entrada_recusada"); ok != 1 || nao != 1 {
		t.Fatalf("auditoria: entrar=%d recusada=%d", ok, nao)
	}
}

// passkey da nuvem: o contador é sempre 0 e isso não é cópia suspeita
func TestPlataformaPasskeySincronizadaContadorZero(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)
	a := novoAutenticador(t)
	a.sincronizada = true
	registrarPasskey(t, h, d, a, "Nuvem")
	expect(t, entrarCom(t, h, a), 200)
	expect(t, entrarCom(t, h, a), 200)
	if n := auditados(t, h, "passkey.contador_suspeito"); n != 0 {
		t.Fatalf("contador zero não é suspeito: %d", n)
	}
}

func TestPlataformaPasskeyDeOutroDono(t *testing.T) {
	const socio = "socio@nitrous.test"
	h := setupPasskey(t, func(c *config.Config) { c.AdminProdutoEmails = []string{emailDono, socio} })
	d := novoDonoPK(t, h)
	c2 := cadastroComEmail(t, h, "Empresa do Sócio", socio)
	seg2, _ := ligarDuasEtapas(t, h, c2)
	d2 := donoPK{client: c2, segredo: seg2}
	ligarPasskey(t, h, d)
	a, b := novoAutenticador(t), novoAutenticador(t)
	registrarPasskey(t, h, d, a, "Do dono")
	registrarPasskey(t, h, d2, b, "Do sócio")

	a.usuario, b.usuario = b.usuario, a.usuario
	expect(t, entrarCom(t, h, a), 401)
	expect(t, entrarCom(t, h, b), 401)
	if n := len(passkeysDe(t, d.client)); n != 1 {
		t.Fatalf("cada dono só vê as próprias: %d", n)
	}
}

func TestPlataformaPasskeyTetoNaConclusao(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)
	var abertos []map[string]any
	for range 11 {
		id, op := desafioDe(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys/iniciar", map[string]any{"nome": "Chave", "codigo": codigoNovo(t, h, d.segredo)}))
		abertos = append(abertos, map[string]any{"desafio_id": id, "credencial": novoAutenticador(t).criar(t, op)})
	}
	for i, corpo := range abertos {
		quer := 201
		if i == 10 {
			quer = 409
		}
		expect(t, nav(t, d.client, "POST", "/v1/plataforma/passkeys", corpo), quer)
	}
}

func TestPlataformaPasskeyAvisoPorEmail(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	memoria := h.app.Mail.(*mail.Memoria)
	chegou := func(assunto string, acao func()) {
		t.Helper()
		antes := len(memoria.Todas())
		acao()
		dbtest.Esperar(t, func() bool {
			for _, m := range memoria.Todas()[antes:] {
				if m.Para == emailDono && strings.Contains(m.Assunto, assunto) {
					return true
				}
			}
			return false
		}, 2*time.Second, func() string { return "faltou o e-mail «" + assunto + "»" })
	}
	chegou("Entrada com passkey ligada", func() { ligarPasskey(t, h, d) })
	var pid string
	chegou("Passkey adicionada", func() { pid = registrarPasskey(t, h, d, novoAutenticador(t), "Celular") })
	chegou("Passkey removida", func() {
		expect(t, d.do("POST", "/v1/plataforma/passkeys/"+pid+"/apagar", map[string]any{"motivo": "celular que eu perdi"}), 204)
	})
	chegou("Entrada com passkey desligada", func() {
		expect(t, d.do("PUT", "/v1/plataforma/passkeys/chave", map[string]any{"ligada": false, "motivo": "voltar ao aplicativo"}), 200)
	})
}

// «Encerrar as outras sessões» no ERP: a tela pergunta quantas passkeys restam e a pessoa remove todas.
func TestPlataformaPasskeyRemoverTodasNoErp(t *testing.T) {
	h := setupPasskey(t)
	d := novoDonoPK(t, h)
	ligarPasskey(t, h, d)
	a := novoAutenticador(t)
	registrarPasskey(t, h, d, a, "Celular")
	registrarPasskey(t, h, d, novoAutenticador(t), "Notebook")

	expect(t, d.do("POST", "/v1/eu/sessoes/encerrar-outras", nil), 200)
	r := d.do("GET", "/v1/eu/passkeys-console", nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(2) {
		t.Fatalf("restam duas: %s", r.Body)
	}
	// quem não tem passkey vê zero e não apaga a de ninguém
	outro, _ := h.empresa("Empresa Comum")
	for _, rota := range [][2]string{{"GET", "/v1/eu/passkeys-console"}, {"POST", "/v1/eu/passkeys-console/apagar"}} {
		r := outro.do(rota[0], rota[1], nil)
		expect(t, r, 200)
		if r.M()["total"] != float64(0) {
			t.Fatalf("outra pessoa: %s", r.Body)
		}
	}
	r = d.do("POST", "/v1/eu/passkeys-console/apagar", nil)
	expect(t, r, 200)
	if r.M()["total"] != float64(2) {
		t.Fatalf("removidas: %s", r.Body)
	}
	expect(t, entrarCom(t, h, a), 401)
	if n := len(passkeysDe(t, d.client)); n != 0 {
		t.Fatalf("sobraram: %d", n)
	}
	if n := auditados(t, h, "passkey.remover"); n != 2 {
		t.Fatalf("auditoria das remoções: %d", n)
	}
}
