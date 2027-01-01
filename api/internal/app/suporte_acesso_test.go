package app_test

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/httpapi"
)

// CD-17: «entrar como suporte», só leitura.

const motivoSuporte = "cliente pediu ajuda com um relatório que não fecha"

type cenarioSuporte struct {
	h           *harness
	dono, admin *client
	empresa     string // id da empresa atendida
	email       string
}

// setupSuporte sobe o console com o dono (duas etapas) e uma empresa atendida. Recurso e permissão começam desligados.
func setupSuporte(t *testing.T) cenarioSuporte {
	t.Helper()
	h := setupConsole(t)
	execSys(t, h, `TRUNCATE plataforma_recursos, plataforma_suporte_sessoes, plataforma_suporte_leituras`)
	dono := donoComDuasEtapas(t, h)
	admin, email := h.empresa("Atendida Pelo Suporte")
	return cenarioSuporte{h: h, dono: dono, admin: admin, email: email, empresa: tenantDe(t, h, email).String()}
}

func (c cenarioSuporte) ligar(t *testing.T, estado string) {
	t.Helper()
	expect(t, c.dono.do("PUT", "/v1/plataforma/recursos/acesso-suporte", map[string]any{"nome": "Acesso de suporte", "estado": estado, "motivo": motivoSuporte}), 200)
}

func (c cenarioSuporte) permitir(t *testing.T, sim bool) {
	t.Helper()
	expect(t, c.admin.do("PUT", "/v1/configuracoes/suporte", map[string]any{"permitido": sim}), 200)
}

var reCodigoSuporte = regexp.MustCompile(`#codigo=([A-Za-z0-9_-]+)`)

// entrar abre um acesso de suporte e devolve o cliente dele.
func (c cenarioSuporte) entrar(t *testing.T) *client {
	t.Helper()
	r := c.dono.do("POST", "/v1/plataforma/empresas/"+c.empresa+"/suporte", map[string]any{"motivo": motivoSuporte})
	expect(t, r, 201)
	m := reCodigoSuporte.FindStringSubmatch(r.M()["url"].(string))
	if m == nil {
		t.Fatalf("endereço sem código: %s", r.Body)
	}
	cod, _ := url.QueryUnescape(m[1])
	r = c.h.anon().do("POST", "/v1/auth/suporte/entrar", map[string]any{"codigo": cod})
	expect(t, r, 200)
	expect(t, c.h.anon().do("POST", "/v1/auth/suporte/entrar", map[string]any{"codigo": cod}), 404) // uso único
	tk := r.M()["access_token"].(string)
	if !strings.HasPrefix(tk, "nsup_") {
		t.Fatalf("token sem o prefixo próprio: %s", tk)
	}
	return &client{h: c.h, token: tk}
}

func recusadoPeloSuporte(t *testing.T, r resp) {
	t.Helper()
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), httpapi.CodigoSuporte) {
		t.Fatalf("403 sem o tipo do acesso de suporte: %s", r.Body)
	}
}

func TestSuporteDesligadoPorPadraoEPermissaoDaEmpresa(t *testing.T) {
	c := setupSuporte(t)
	rota := "/v1/plataforma/empresas/" + c.empresa + "/suporte"
	corpo := map[string]any{"motivo": motivoSuporte}

	// desligado na plataforma: nada muda para a empresa e o console recusa
	var cfg struct {
		Disponivel, Permitido bool
	}
	r := c.admin.do("GET", "/v1/configuracoes/suporte", nil)
	expect(t, r, 200)
	r.JSON(&cfg)
	if cfg.Disponivel || cfg.Permitido {
		t.Fatalf("deveria começar desligado: %s", r.Body)
	}
	expect(t, c.dono.do("POST", rota, corpo), 409)
	expect(t, c.admin.do("PUT", "/v1/configuracoes/suporte", map[string]any{"permitido": true}), 409)

	c.ligar(t, "todas")
	expect(t, c.dono.do("POST", rota, corpo), 409) // a empresa ainda não permite
	c.permitir(t, true)
	expect(t, c.dono.do("POST", rota, map[string]any{"motivo": "curto"}), 422)

	// só o dono: os demais recebem 404 (e sem login, 401)
	outro, _ := c.h.empresa("Empresa Qualquer Suporte")
	for _, m := range []string{"GET", "POST"} {
		var b map[string]any
		if m == "POST" {
			b = corpo
		}
		expect(t, outro.do(m, rota, b), 404)
		expect(t, c.admin.do(m, rota, b), 404)
		expect(t, c.h.anon().do(m, rota, b), 401)
	}
	// chave de API não muda a permissão
	chave, _ := c.h.chaveMCP(t, c.admin, "Robô", "mcp:read", "mcp:write")
	if r := (&client{h: c.h, token: chave}).do("PUT", "/v1/configuracoes/suporte", map[string]any{"permitido": false}); r.Status == 200 {
		t.Fatalf("chave de API mudou o acesso de suporte: %s", r.Body)
	}
}

func TestSuporteSoLeituraEmTodasAsRotas(t *testing.T) {
	c := setupSuporte(t)
	c.ligar(t, "todas")
	c.permitir(t, true)
	sup := c.entrar(t)

	r := c.h.anon().do("GET", "/v1/openapi.json", nil)
	expect(t, r, 200)
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string           `json:"operationId"`
			Security    []map[string]any `json:"security"`
		}
	}
	r.JSON(&spec)
	abertas := map[string]bool{}
	for _, id := range httpapi.LeiturasDeSuporte() {
		abertas[id] = false
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	recusadas, escritas := 0, 0
	for caminho, ops := range spec.Paths {
		for metodo, op := range ops {
			if len(op.Security) == 0 || op.OperationID == httpapi.OperacaoEncerrarSuporte {
				continue
			}
			metodo = strings.ToUpper(metodo)
			rota := "/v1" + param.ReplaceAllString(caminho, "00000000-0000-0000-0000-000000000001")
			var corpo any
			if metodo != "GET" {
				corpo = map[string]any{}
				escritas++
			}
			res := sup.do(metodo, rota, corpo)
			if _, ok := abertas[op.OperationID]; ok && metodo == "GET" {
				abertas[op.OperationID] = true
				// nem recusa (gravaria numa transação só de leitura) nem falha
				if res.Status >= 500 || strings.Contains(string(res.Body), httpapi.CodigoSuporte) {
					t.Errorf("consulta aberta ao suporte falhou: %s %s → %d %s", metodo, rota, res.Status, res.Body)
				}
				continue
			}
			recusadas++
			if res.Status != 403 || !strings.Contains(string(res.Body), httpapi.CodigoSuporte) {
				t.Errorf("deveria recusar: %s %s (%s) → %d %s", metodo, rota, op.OperationID, res.Status, res.Body)
			}
		}
	}
	for id, achou := range abertas {
		if !achou {
			t.Errorf("a lista do suporte cita uma consulta que não existe: %s", id)
		}
	}
	if recusadas < 300 || escritas < 200 {
		t.Fatalf("o teste não percorreu as rotas: %d recusadas, %d escritas", recusadas, escritas)
	}
	// o MCP inteiro responde 403
	if res := sup.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}); res.Status != 403 {
		t.Fatalf("MCP: %d %s", res.Status, res.Body)
	}
}

func TestSuporteMascaraIsolaAuditaESai(t *testing.T) {
	c := setupSuporte(t)
	r := c.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Ana do Suporte", "documento": "123.456.789-09", "email": "ana@nitrous.test", "celular": "(75) 99104-9960"})
	expect(t, r, 201)
	meu := r.M()["id"].(string)
	vizinho, emailVizinho := c.h.empresa("Vizinha Do Suporte")
	r = vizinho.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da Vizinha"})
	expect(t, r, 201)
	alheio := r.M()["id"].(string)
	// ligado só para a vizinha: a empresa atendida ainda não está na lista
	expect(t, c.dono.do("PUT", "/v1/plataforma/recursos/acesso-suporte", map[string]any{"nome": "Acesso de suporte", "estado": "algumas",
		"empresas": []string{tenantDe(t, c.h, emailVizinho).String()}, "motivo": motivoSuporte}), 200)
	expect(t, c.admin.do("PUT", "/v1/configuracoes/suporte", map[string]any{"permitido": true}), 409)
	c.ligar(t, "todas")
	c.permitir(t, true)
	sup := c.entrar(t)

	me := sup.do("GET", "/v1/auth/me", nil)
	expect(t, me, 200)
	if !strings.Contains(string(me.Body), "Suporte Nitrous") || !strings.Contains(string(me.Body), `"suporte"`) || strings.Contains(string(me.Body), c.email) {
		t.Fatalf("me do suporte: %s", me.Body)
	}
	for _, rota := range []string{"/v1/clientes", "/v1/clientes/" + meu} {
		r = sup.do("GET", rota, nil)
		expect(t, r, 200)
		corpo := string(r.Body)
		if !strings.Contains(corpo, "Ana do Suporte") || strings.Contains(corpo, "123.456.789-09") || strings.Contains(corpo, "12345678909") || strings.Contains(corpo, "ana@nitrous.test") || strings.Contains(corpo, "99104-9960") {
			t.Fatalf("%s sem máscara: %s", rota, corpo)
		}
		if strings.Contains(corpo, "Cliente da Vizinha") {
			t.Fatalf("outra empresa visível: %s", corpo)
		}
	}
	expect(t, sup.do("GET", "/v1/clientes/"+alheio, nil), 404)
	recusadoPeloSuporte(t, sup.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Não entra"}))
	recusadoPeloSuporte(t, sup.do("GET", "/v1/chaves-api", nil))
	recusadoPeloSuporte(t, sup.do("GET", "/v1/plataforma/empresas", nil))

	// a empresa vê quem entrou, por quê e quantas consultas; a auditoria dos dois lados tem a entrada
	hist := c.admin.do("GET", "/v1/configuracoes/suporte", nil)
	expect(t, hist, 200)
	if !strings.Contains(string(hist.Body), motivoSuporte) || strings.Contains(string(hist.Body), `"consultas":0`) {
		t.Fatalf("histórico da empresa: %s", hist.Body)
	}
	aud := c.dono.do("GET", "/v1/plataforma/auditoria", nil)
	expect(t, aud, 200)
	if !strings.Contains(string(aud.Body), "empresa.suporte_abrir") || !strings.Contains(string(aud.Body), motivoSuporte) {
		t.Fatalf("auditoria do console: %s", aud.Body)
	}

	expect(t, sup.do("POST", "/v1/auth/suporte/encerrar", nil), 204)
	expect(t, sup.do("GET", "/v1/auth/me", nil), 401)
	var entrou, saiu, motivo int
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE acao = 'entrou'), count(*) FILTER (WHERE acao = 'saiu'),
		count(*) FILTER (WHERE dados->>'motivo' = $2) FROM audit_log WHERE tenant_id = $1 AND entidade = 'suporte' AND ator_tipo = 'suporte'`,
		c.empresa, motivoSuporte).Scan(&entrou, &saiu, &motivo); err != nil {
		t.Fatal(err)
	}
	if entrou != 1 || saiu != 1 || motivo != 1 {
		t.Fatalf("auditoria da empresa: entrou=%d saiu=%d motivo=%d", entrou, saiu, motivo)
	}
	aud = c.dono.do("GET", "/v1/plataforma/auditoria", nil)
	if !strings.Contains(string(aud.Body), "empresa.suporte_sair") {
		t.Fatalf("saída fora da auditoria do console: %s", aud.Body)
	}
}

func TestSuporteAcabaSozinhoOuPorRevogacao(t *testing.T) {
	c := setupSuporte(t)
	c.ligar(t, "todas")
	c.permitir(t, true)
	morreu := func(sup *client, porque string) {
		t.Helper()
		expect(t, sup.do("GET", "/v1/auth/me", nil), 401)
		var por string
		if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT encerrada_por FROM plataforma_suporte_sessoes ORDER BY criada_em DESC, id DESC LIMIT 1`).Scan(&por); err != nil || por != porque {
			t.Fatalf("encerrada por %q (%v), queria %q", por, err, porque)
		}
	}

	// prazo de 30 minutos
	sup := c.entrar(t)
	expect(t, sup.do("GET", "/v1/auth/me", nil), 200)
	agora := c.h.app.Plataforma.Now
	c.h.app.Plataforma.Now = func() time.Time { return time.Now().Add(31 * time.Minute) }
	morreu(sup, "prazo")
	c.h.app.Plataforma.Now = agora

	// um acesso novo termina o anterior
	velho := c.entrar(t)
	sup = c.entrar(t)
	expect(t, velho.do("GET", "/v1/auth/me", nil), 401)
	expect(t, sup.do("GET", "/v1/auth/me", nil), 200)

	c.permitir(t, false)
	morreu(sup, "a empresa desativou a permissão")
	c.permitir(t, true)

	sup = c.entrar(t)
	c.ligar(t, "desligado")
	morreu(sup, "recurso desativado")
	c.ligar(t, "todas")

	sup = c.entrar(t)
	expect(t, c.dono.do("POST", "/v1/plataforma/empresas/"+c.empresa+"/acoes", map[string]any{"acao": "suspender", "motivo": motivoSuporte}), 200)
	morreu(sup, "empresa suspensa")
	expect(t, c.dono.do("POST", "/v1/plataforma/empresas/"+c.empresa+"/acoes", map[string]any{"acao": "reativar", "motivo": motivoSuporte}), 200)

	// o dono sai do console (a família da sessão é revogada)
	sup = c.entrar(t)
	execSys(t, c.h, `UPDATE refresh_tokens SET revoked_at = now() - interval '1 minute' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = $1)`, emailDono)
	morreu(sup, "saída do console")
}
