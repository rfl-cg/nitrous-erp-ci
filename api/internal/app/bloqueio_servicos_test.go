package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// SAAS-03: bloqueio dos serviços fora do plano. Sai desativado; só os testes o ativam.

const rotaIntermediadores = "/v1/fiscal/intermediadores"

// ligarBloqueio ativa a chave direto no banco. A chave é do sistema inteiro: sai no fim do teste.
func ligarBloqueio(t *testing.T, h *harness) {
	t.Helper()
	execSys(t, h, `INSERT INTO plataforma_config (chave, valor) VALUES ('bloqueio_servicos', '{"ligado":true,"versao":1}')
		ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor`)
	h.app.Liberacao.Invalidar()
	limparBloqueio(t, h)
}

func limparBloqueio(t *testing.T, h *harness) {
	t.Helper()
	t.Cleanup(func() { execSys(t, h, `DELETE FROM plataforma_config WHERE chave = 'bloqueio_servicos'`) })
}

func nomeDoServico(t *testing.T, h *harness, codigo string) string {
	t.Helper()
	var s string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT nome FROM plataforma_servicos WHERE codigo = $1`, codigo).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func intermediadorDoBloqueio(n string) map[string]any {
	return map[string]any{"nome": "Marketplace " + n, "cnpj": "11222333000181", "id_cad_int_tran": "loja-" + n}
}

// recusadoPorPlano confere o 403 inteiro: tipo e texto.
func recusadoPorPlano(t *testing.T, h *harness, r resp) {
	t.Helper()
	expect(t, r, 403)
	quer := "O serviço «" + nomeDoServico(t, h, "fiscal") + "» não está incluído no plano da empresa. Os dados continuam disponíveis para consulta."
	if r.M()["type"] != "/problemas/servico-nao-contratado" || r.M()["detail"] != quer {
		t.Fatalf("recusa: %s", r.Body)
	}
}

// foraDoPlanoDe devolve as permissões recusadas a uma pessoa da empresa, pelo mesmo caminho das sessões.
func foraDoPlanoDe(h *harness, empresa uuid.UUID, tipo string) int {
	p := h.app.Liberacao.Aplicar(context.Background(), authctx.Principal{TenantID: empresa, Tipo: tipo})
	return len(p.ForaDoPlano)
}

type servicosDaConta struct {
	Ativo    bool `json:"ativo"`
	Servicos []struct {
		Codigo     string `json:"codigo"`
		Contratado bool   `json:"contratado"`
	} `json:"servicos"`
	Permissoes map[string]string `json:"permissoes"`
}

func servicosDe(t *testing.T, c *client) servicosDaConta {
	t.Helper()
	r := c.do("GET", "/v1/conta/servicos", nil)
	expect(t, r, 200)
	var s servicosDaConta
	r.JSON(&s)
	return s
}

func TestBloqueioDesativadoNaoMudaNada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Bloqueio Desligado")
	id := empresaDe(t, h, "Bloqueio Desligado")
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	agente := h.sessaoMCP(t, c, "mcp:write")
	foraDoPlano(t, h, id)

	expect(t, c.do("POST", rotaIntermediadores, intermediadorDoBloqueio("1")), 201)
	if _, err := chamarMCP(agente, "salvar_tributacao", map[string]any{"grupo": map[string]any{"nome": "Grupo com a chave desativada", "regras": regrasTributacaoMCP("18")}}); err != nil {
		t.Fatalf("com o bloqueio desativado o MCP não muda: %v", err)
	}
	if s := servicosDe(t, c); s.Ativo || len(s.Servicos) != 0 || len(s.Permissoes) != 0 {
		t.Fatalf("desativado não informa serviço nenhum: %+v", s)
	}
	if n := foraDoPlanoDe(h, id, "usuario"); n != 0 {
		t.Fatalf("desativado não recusa permissão: %d", n)
	}
}

func TestBloqueioRecusaCriarEPermiteConsultar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Bloqueio Fora")
	id := empresaDe(t, h, "Bloqueio Fora")
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	agente := h.sessaoMCP(t, c, "mcp:write")
	r := c.do("POST", rotaIntermediadores, intermediadorDoBloqueio("antes"))
	expect(t, r, 201)
	criado := r.M()["id"].(string)
	foraDoPlano(t, h, id)
	ligarBloqueio(t, h)

	recusadoPorPlano(t, h, c.do("POST", rotaIntermediadores, intermediadorDoBloqueio("depois")))
	// MCP com chave de API (a sessão do agente usa uma): a mesma frase
	_, err := chamarMCP(agente, "salvar_tributacao", map[string]any{"grupo": map[string]any{"nome": "Recusado", "regras": regrasTributacaoMCP("18")}})
	if err == nil || !strings.Contains(err.Error(), "não está incluído no plano da empresa") {
		t.Fatalf("MCP deveria recusar: %v", err)
	}
	// consulta e exclusão continuam
	lista := c.do("GET", rotaIntermediadores, nil)
	expect(t, lista, 200)
	if !strings.Contains(string(lista.Body), "Marketplace antes") {
		t.Fatalf("o cadastrado antes continua à vista: %s", lista.Body)
	}
	expect(t, c.do("DELETE", rotaIntermediadores+"/"+criado, nil), 204)
	// a base não é afetada
	expect(t, c.do("GET", "/v1/lojas/gestao", nil), 200)

	s := servicosDe(t, c)
	contratado := map[string]bool{}
	for _, x := range s.Servicos {
		contratado[x.Codigo] = x.Contratado
	}
	if !s.Ativo || contratado["fiscal"] || s.Permissoes["fiscal.auxiliares.criar"] != "fiscal" {
		t.Fatalf("serviços da conta: %+v", s)
	}
	if _, tem := contratado["contabilidade_sped"]; tem {
		t.Fatalf("serviço sem nada bloqueável não é listado: %+v", s.Servicos)
	}
}

// Cada isenção, uma a uma, partindo de uma empresa que o bloqueio alcança.
func TestBloqueioIsencoes(t *testing.T) {
	h := setup(t)
	h.empresa("Bloqueio Isencoes")
	id := empresaDe(t, h, "Bloqueio Isencoes")
	foraDoPlano(t, h, id)
	ligarBloqueio(t, h)
	alcancada := func() {
		t.Helper()
		h.app.Liberacao.Invalidar()
		if foraDoPlanoDe(h, id, "usuario") == 0 {
			t.Fatal("a empresa ativa fora do plano deveria ter permissões recusadas")
		}
	}
	alcancada()
	for _, tipo := range []string{"chave_api", "oauth"} {
		if foraDoPlanoDe(h, id, tipo) == 0 {
			t.Fatalf("%s segue a regra da sessão", tipo)
		}
	}
	for _, tipo := range []string{"sistema", "contador", ""} {
		if n := foraDoPlanoDe(h, id, tipo); n != 0 {
			t.Fatalf("principal %q nunca é bloqueado: %d", tipo, n)
		}
	}
	for nome, sql := range map[string]string{
		"período de teste": `UPDATE tenants SET situacao = 'teste' WHERE id = $1`,
		"suspensa":         `UPDATE tenants SET situacao = 'suspensa' WHERE id = $1`,
		"cancelada":        `UPDATE tenants SET situacao = 'cancelada' WHERE id = $1`,
		"sem limites":      `UPDATE tenants SET sem_limites = true WHERE id = $1`,
		"todos liberados":  `INSERT INTO plataforma_liberacoes (id, empresa_id, servico, origem, motivo) VALUES (gen_random_uuid(), $1, '*', 'manual', 'isenção de teste')`,
	} {
		if _, err := h.db.Sys.Exec(context.Background(), sql, id); err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		h.app.Liberacao.Invalidar()
		if n := foraDoPlanoDe(h, id, "usuario"); n != 0 {
			t.Errorf("%s: %d permissões recusadas", nome, n)
		}
		execSys(t, h, `DELETE FROM plataforma_liberacoes WHERE motivo = 'isenção de teste'`)
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE tenants SET situacao = 'ativa', sem_limites = false WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		alcancada()
	}
}

// Luxus e RDM: empresa que já era ativa recebeu «todos os serviços» na migration 2620 e nunca é bloqueada.
func TestBloqueioNuncaAlcancaEmpresaAntigaLuxusRDM(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	c, _ := h.empresa("Loja Antiga")
	id := empresaDe(t, h, "Loja Antiga")
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	agente := h.sessaoMCP(t, c, "mcp:write")
	foraDoPlano(t, h, id)
	// a mesma linha que a migration 2620 grava (TestLiberacaoMigracaoLiberaQuemJaExiste)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO plataforma_liberacoes (id, empresa_id, servico, origem, motivo) VALUES (gen_random_uuid(), $1, '*', 'manual', 'empresa anterior aos planos')`, id); err != nil {
		t.Fatal(err)
	}
	ligarBloqueio(t, h)

	expect(t, c.do("POST", rotaIntermediadores, intermediadorDoBloqueio("1")), 201)
	if _, err := chamarMCP(agente, "salvar_tributacao", map[string]any{"grupo": map[string]any{"nome": "Empresa antiga", "regras": regrasTributacaoMCP("18")}}); err != nil {
		t.Fatalf("empresa antiga não é bloqueada no MCP: %v", err)
	}
	var p previaBloqueio
	dono.do("GET", "/v1/plataforma/liberacoes/bloqueio", nil).JSON(&p)
	if p.afetada(id) {
		t.Fatalf("empresa antiga não aparece como afetada: %+v", p.Afetadas)
	}
	if p.motivo(id) != "liberacao_manual" {
		t.Fatalf("empresa antiga aparece como isenta pela liberação: %q", p.motivo(id))
	}
}

// A liberação de uma empresa não vale para outra, e conceder, retirar e desativar valem na requisição seguinte.
func TestBloqueioLiberacaoPorEmpresaValeNaHora(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	a, _ := h.empresa("Bloqueio A")
	b, _ := h.empresa("Bloqueio B")
	idA, idB := empresaDe(t, h, "Bloqueio A"), empresaDe(t, h, "Bloqueio B")
	foraDoPlano(t, h, idA)
	foraDoPlano(t, h, idB)
	ligarBloqueio(t, h)

	recusadoPorPlano(t, h, a.do("POST", rotaIntermediadores, intermediadorDoBloqueio("a1")))
	r := dono.do("POST", "/v1/plataforma/liberacoes", map[string]any{"empresa_id": idB, "servico": "fiscal", "motivo": "cortesia combinada com a B"})
	expect(t, r, 201)
	liberacao := r.M()["id"].(string)
	expect(t, b.do("POST", rotaIntermediadores, intermediadorDoBloqueio("b1")), 201)
	recusadoPorPlano(t, h, a.do("POST", rotaIntermediadores, intermediadorDoBloqueio("a2")))

	expect(t, dono.do("POST", "/v1/plataforma/liberacoes/"+liberacao+"/retirar", map[string]any{"motivo": "fim da cortesia combinada"}), 200)
	recusadoPorPlano(t, h, b.do("POST", rotaIntermediadores, intermediadorDoBloqueio("b2")))

	expect(t, dono.do("POST", "/v1/plataforma/liberacoes/bloqueio/desativar", map[string]any{"motivo": "fim do teste de bloqueio"}), 200)
	expect(t, a.do("POST", rotaIntermediadores, intermediadorDoBloqueio("a3")), 201)
	expect(t, b.do("POST", rotaIntermediadores, intermediadorDoBloqueio("b3")), 201)
}

func TestBloqueioFalhaNoBancoNaoBloqueia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Bloqueio Falha")
	id := empresaDe(t, h, "Bloqueio Falha")
	foraDoPlano(t, h, id)
	ligarBloqueio(t, h)
	recusadoPorPlano(t, h, c.do("POST", rotaIntermediadores, intermediadorDoBloqueio("1")))

	restaurar := func() { execSys(t, h, `GRANT EXECUTE ON FUNCTION app_liberacao_empresa() TO nitrous_app`) }
	execSys(t, h, `REVOKE EXECUTE ON FUNCTION app_liberacao_empresa() FROM nitrous_app`)
	t.Cleanup(restaurar)
	h.app.Liberacao.Invalidar()
	expect(t, c.do("POST", rotaIntermediadores, intermediadorDoBloqueio("2")), 201)
	restaurar()
	h.app.Liberacao.Invalidar()
	recusadoPorPlano(t, h, c.do("POST", rotaIntermediadores, intermediadorDoBloqueio("3")))
}

// Com o cache quente, nenhuma requisição consulta a liberação, com a chave ativada ou desativada.
func TestBloqueioSemConsultaPorRequisicao(t *testing.T) {
	espiao := &contaConsultas{trecho: "app_liberacao_empresa"}
	h := setupTracer(t, 0, espiao, nil)
	c, _ := h.empresa("Bloqueio Cache")
	id := empresaDe(t, h, "Bloqueio Cache")
	foraDoPlano(t, h, id)
	for _, ligado := range []bool{false, true} {
		if ligado {
			ligarBloqueio(t, h)
		}
		h.app.Liberacao.Invalidar()
		antes := espiao.n.Load()
		for i := range 4 {
			c.do("POST", rotaIntermediadores, intermediadorDoBloqueio(map[bool]string{false: "d", true: "l"}[ligado]+string(rune('a'+i))))
		}
		if n := espiao.n.Load() - antes; n != 1 {
			t.Fatalf("ligado=%v: %d consultas em 4 requisições, esperava 1", ligado, n)
		}
	}
}

type previaBloqueio struct {
	Ativo    bool   `json:"ativo"`
	Versao   string `json:"versao"`
	Afetadas []struct {
		EmpresaID uuid.UUID `json:"empresa_id"`
		Servicos  []struct {
			Codigo string `json:"codigo"`
			Usos   int64  `json:"usos"`
		} `json:"servicos"`
	} `json:"afetadas"`
	Isentas []struct {
		EmpresaID uuid.UUID `json:"empresa_id"`
		Motivo    string    `json:"motivo"`
	} `json:"isentas"`
}

func (p previaBloqueio) afetada(id uuid.UUID) bool {
	for _, e := range p.Afetadas {
		if e.EmpresaID == id {
			return true
		}
	}
	return false
}

func (p previaBloqueio) motivo(id uuid.UUID) string {
	for _, e := range p.Isentas {
		if e.EmpresaID == id {
			return e.Motivo
		}
	}
	return ""
}

func TestBloqueioConsoleAtivaComCodigoEAudita(t *testing.T) {
	h := setupConsole(t)
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	segredo, _ := ligarDuasEtapas(t, h, dono)
	relogio := h.app.IAM.Now // o código usado para ligar não vale de novo: o relógio passa para o passo seguinte
	h.app.IAM.Now = func() time.Time { return relogio().Add(time.Minute) }
	c, _ := h.empresa("Bloqueio Previa")
	id := empresaDe(t, h, "Bloqueio Previa")
	descarregar(t, h)
	foraDoPlano(t, h, id)
	intermediadorPor(t, c, 1)
	descarregar(t, h)
	limparBloqueio(t, h)
	const rota = "/v1/plataforma/liberacoes/bloqueio"

	expect(t, h.anon().do("GET", rota, nil), 401)
	expect(t, c.do("GET", rota, nil), 404)
	expect(t, c.do("POST", rota+"/ativar", map[string]any{"motivo": "sem ser o dono do sistema", "codigo": "123456", "ciente": true, "versao": "x"}), 404)
	expect(t, c.do("POST", rota+"/desativar", map[string]any{"motivo": "sem ser o dono do sistema"}), 404)

	var p previaBloqueio
	r := dono.do("GET", rota, nil)
	expect(t, r, 200)
	r.JSON(&p)
	usos := int64(-1)
	for _, e := range p.Afetadas {
		if e.EmpresaID == id {
			for _, s := range e.Servicos {
				if s.Codigo == "fiscal" {
					usos = s.Usos
				}
			}
		}
	}
	if p.Ativo || p.Versao == "" || usos != 1 {
		t.Fatalf("prévia (usos do fiscal = %d): %s", usos, r.Body)
	}

	pedido := func(mudar map[string]any) map[string]any {
		m := map[string]any{"motivo": "ativação conferida com a lista", "codigo": codigoAgora(t, h, segredo), "ciente": true, "versao": p.Versao}
		for k, v := range mudar {
			if v == nil {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		return m
	}
	for nome, ruim := range map[string]map[string]any{
		"sem código":    pedido(map[string]any{"codigo": nil}),
		"código errado": pedido(map[string]any{"codigo": "000000"}),
		"sem ciência":   pedido(map[string]any{"ciente": false}),
		"motivo curto":  pedido(map[string]any{"motivo": "curto"}),
	} {
		if r := dono.do("POST", rota+"/ativar", ruim); r.Status < 400 || r.Status >= 500 {
			t.Fatalf("%s: %d %s", nome, r.Status, r.Body)
		}
		var agora previaBloqueio
		dono.do("GET", rota, nil).JSON(&agora)
		if agora.Ativo {
			t.Fatalf("%s: ativou mesmo assim", nome)
		}
	}
	r = dono.do("POST", rota+"/ativar", pedido(map[string]any{"versao": "0000000000000000"}))
	expect(t, r, 409)
	if r.M()["type"] != "/problemas/bloqueio-previa-mudou" {
		t.Fatalf("lista vencida: %s", r.Body)
	}
	r = dono.do("POST", rota+"/ativar", pedido(nil))
	expect(t, r, 200)
	r.JSON(&p)
	if !p.Ativo {
		t.Fatalf("ativado: %s", r.Body)
	}
	expect(t, dono.do("POST", rota+"/ativar", pedido(nil)), 409)
	recusadoPorPlano(t, h, c.do("POST", rotaIntermediadores, intermediadorDoBloqueio("depois")))

	expect(t, dono.do("POST", rota+"/desativar", map[string]any{"motivo": "curto"}), 422)
	expect(t, dono.do("POST", rota+"/desativar", map[string]any{"motivo": "fim da conferência do bloqueio"}), 200)
	expect(t, dono.do("POST", rota+"/desativar", map[string]any{"motivo": "fim da conferência do bloqueio"}), 409)

	var auditoria string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(string_agg(acao, ' ' ORDER BY ocorrido_em, id), '') FROM plataforma_auditoria WHERE acao LIKE 'bloqueio_servicos.%'`).Scan(&auditoria); err != nil {
		t.Fatal(err)
	}
	if auditoria != "bloqueio_servicos.ativar bloqueio_servicos.desativar" {
		t.Fatalf("auditoria: %s", auditoria)
	}
	var guardado string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT valor FROM plataforma_config WHERE chave = 'bloqueio_servicos'`).Scan(&guardado); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Ligado bool `json:"ligado"`
		Versao int  `json:"versao"`
	}
	if err := json.Unmarshal([]byte(guardado), &cfg); err != nil || cfg.Ligado || cfg.Versao != 2 {
		t.Fatalf("chave guardada: %s (%v)", guardado, err)
	}
}
