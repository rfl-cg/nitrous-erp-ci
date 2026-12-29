package app_test

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/webhooks"
)

// CON-06: automação aberta. Gatilhos com exemplo, assinatura e cancelamento no formato REST hook com chave de API, entrega
// assinada pelo motor de webhooks existente, «enviar exemplo» e o cartão na Central.

func chaveAutomacao(t *testing.T, x cenarioWH, escopos ...string) *client {
	t.Helper()
	r := x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Zapier", "escopos": escopos})
	expect(t, r, 201)
	return &client{h: x.c.h, token: r.M()["chave"].(string)}
}

func TestAutomacaoGatilhosEAmostras(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Automacao Catalogo", 3)
	k := chaveAutomacao(t, x, "automacao")

	r := k.do("GET", "/v1/automacao/gatilhos", nil)
	expect(t, r, 200)
	var l []map[string]any
	r.JSON(&l)
	if len(l) < 20 || l[0]["tipo"] != "venda.criada" || l[0]["destaque"] != true {
		t.Fatalf("catálogo: %d itens, primeiro %v", len(l), l[0])
	}
	vistos := map[string]bool{}
	for _, g := range l {
		vistos[g["tipo"].(string)] = true
		a := g["amostra"].(map[string]any)
		if a["tipo"] != g["tipo"] || a["canal"] != "exemplo" || a["carga"] == nil {
			t.Fatalf("amostra de %v: %v", g["tipo"], a)
		}
	}
	for _, tp := range []string{"venda.criada", "orcamento.criado", "cliente.criado", "estoque.abaixo_do_minimo", "lancamento.vencido", "nota.autorizada"} {
		if !vistos[tp] {
			t.Fatalf("falta o gatilho %s", tp)
		}
	}
	// eventos internos não são gatilhos
	if vistos["webhook.desligado"] || vistos["estoque.saldo_alterado"] || vistos["cobranca.passo"] {
		t.Fatal("evento interno apareceu como gatilho")
	}
	r = k.do("GET", "/v1/automacao/gatilhos/venda.criada/amostras", nil)
	expect(t, r, 200)
	var am []map[string]any
	r.JSON(&am)
	if len(am) != 1 || am[0]["carga"].(map[string]any)["total"] != "150.00" {
		t.Fatalf("amostras: %s", r.Body)
	}
	expect(t, k.do("GET", "/v1/automacao/gatilhos/nao.existe/amostras", nil), 404)

	// chave só de leitura (mcp:read) vê o catálogo e as assinaturas (config.webhooks.ver, MCP-37), mas não assina, não cancela
	// nem envia exemplo; token inválido é 401
	leitura := chaveAutomacao(t, x, "mcp:read")
	expect(t, leitura.do("GET", "/v1/automacao/gatilhos", nil), 200)
	expect(t, leitura.do("POST", "/v1/automacao/assinaturas", map[string]any{"plataforma": "zapier", "evento": "venda.criada", "url": "https://exemplo.nitrous.test/hook"}), 403)
	expect(t, leitura.do("POST", "/v1/automacao/assinaturas/"+uuid.NewString()+"/exemplo", nil), 403)
	expect(t, (&client{h: h, token: "nk_xx_yy"}).do("GET", "/v1/automacao/gatilhos", nil), 401)
	// a chave de automação não abre as outras rotas da API, nem o MCP (nem as ferramentas de webhook)
	expect(t, k.do("GET", "/v1/webhooks", nil), 401)
	if s, err := mcpSession(t, h, k.token); err == nil { // mcp-sessao:ok chave de automação, falha esperada
		s.Close()
		t.Fatal("a chave de automação não pode abrir sessão no MCP")
	}
	// e não se mistura com os escopos do MCP; no OAuth o escopo não existe
	expect(t, x.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Mista", "escopos": []string{"automacao", "mcp:read"}}), 422)
}

func TestAutomacaoAssinarEntregarEExemplo(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Automacao Entrega", 3)
	rec := novoReceptor(t)
	k := chaveAutomacao(t, x, "automacao")

	r := k.do("POST", "/v1/automacao/assinaturas", map[string]any{"plataforma": "zapier", "evento": "venda.criada", "url": rec.URL})
	expect(t, r, 201)
	ass := r.M()
	id, seg := ass["id"].(string), ass["segredo"].(string)
	if ass["plataforma"] != "zapier" || ass["evento"] != "venda.criada" || !strings.HasPrefix(seg, "whsec_") || ass["nome"] != "Zapier: venda.criada" {
		t.Fatalf("assinatura: %s", r.Body)
	}
	// o webhook é o de sempre, com origem
	if w := x.obter(t, id); w["origem"] != "zapier" || w["situacao"] != "ativo" {
		t.Fatalf("webhook: %v", w)
	}
	expect(t, k.do("POST", "/v1/automacao/assinaturas", map[string]any{"plataforma": "zapier", "evento": "nao.existe", "url": rec.URL}), 422)
	for _, curinga := range []string{"*", "venda.*", "webhook.desligado"} {
		expect(t, k.do("POST", "/v1/automacao/assinaturas", map[string]any{"plataforma": "zapier", "evento": curinga, "url": rec.URL}), 422)
	}

	// um fato real vai assinado pelo mesmo motor
	agg := uuid.New()
	x.publicar(t, h, eventos.VendaCriada, agg)
	x.publicar(t, h, eventos.ClienteCriado, uuid.New())
	rodadas(t, h, 1)
	reqs := rec.pedidos()
	if len(reqs) != 1 || reqs[0].H.Get("Nitrous-Event-Type") != "venda.criada" {
		t.Fatalf("entregas: %d", len(reqs))
	}
	if err := webhooks.Conferir(reqs[0].H.Get("Nitrous-Signature"), reqs[0].Corpo, seg, time.Now()); err != nil {
		t.Fatalf("assinatura: %v", err)
	}

	// enviar exemplo: o exemplo do evento assinado, assinado, marcado como teste
	r = k.do("POST", "/v1/automacao/assinaturas/"+id+"/exemplo", nil)
	expect(t, r, 200)
	if res := r.M(); res["entregue"] != true {
		t.Fatalf("exemplo: %s", r.Body)
	}
	reqs = rec.pedidos()
	if len(reqs) != 2 || reqs[1].H.Get("Nitrous-Event-Type") != "venda.criada" {
		t.Fatalf("o exemplo deveria chegar: %d", len(reqs))
	}
	if err := webhooks.Conferir(reqs[1].H.Get("Nitrous-Signature"), reqs[1].Corpo, seg, time.Now()); err != nil {
		t.Fatalf("assinatura do exemplo: %v", err)
	}
	var env map[string]any
	_ = json.Unmarshal(reqs[1].Corpo, &env)
	if env["canal"] != "exemplo" || env["carga"].(map[string]any)["total"] != "150.00" {
		t.Fatalf("envelope do exemplo: %s", reqs[1].Corpo)
	}
	// o mesmo envelope de /amostras, só com id e hora novos
	var am []map[string]any
	k.do("GET", "/v1/automacao/gatilhos/venda.criada/amostras", nil).JSON(&am)
	for _, campo := range []string{"agregado_id", "agregado", "versao", "canal", "carga", "ator_tipo"} {
		if !reflect.DeepEqual(env[campo], am[0][campo]) {
			t.Fatalf("campo %s do exemplo difere da amostra: %v x %v", campo, env[campo], am[0][campo])
		}
	}
	if env["id"] == am[0]["id"] {
		t.Fatal("o exemplo deveria ter id novo")
	}
	if n := contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE webhook_id = $1 AND teste AND evento_tipo = 'venda.criada'`, id); n != 1 {
		t.Fatalf("o exemplo deveria ficar no histórico como teste: %d", n)
	}

	// lista só as de automação, por plataforma
	manual := x.criar(t, rec.URL, "*")
	r = k.do("GET", "/v1/automacao/assinaturas?plataforma=zapier", nil)
	expect(t, r, 200)
	var ls []map[string]any
	r.JSON(&ls)
	if len(ls) != 1 {
		t.Fatalf("lista: %s", r.Body)
	}
	for _, a := range ls {
		if a["id"] == manual.ID {
			t.Fatal("o webhook manual não é assinatura de automação")
		}
	}
	// o manual não se cancela nem se testa por aqui
	expect(t, k.do("DELETE", "/v1/automacao/assinaturas/"+manual.ID, nil), 404)
	expect(t, k.do("POST", "/v1/automacao/assinaturas/"+manual.ID+"/exemplo", nil), 404)

	// cancelar: some e para de receber
	expect(t, k.do("DELETE", "/v1/automacao/assinaturas/"+id+"?plataforma=make", nil), 404) // outra plataforma: não cancela
	expect(t, k.do("DELETE", "/v1/automacao/assinaturas/"+id+"?plataforma=zapier", nil), 204)
	expect(t, k.do("DELETE", "/v1/automacao/assinaturas/"+id, nil), 404)
	antes := len(rec.pedidos())
	x.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)
	for _, p := range rec.pedidos()[antes:] {
		if p.H.Get("Nitrous-Event-Type") == "venda.criada" && contar(t, h, `SELECT count(*) FROM webhooks WHERE id = $1`, id) != 0 {
			t.Fatal("a assinatura cancelada ainda recebeu")
		}
	}
}

func TestAutomacaoCentralEIsolamento(t *testing.T) {
	h := setup(t)
	a := novoCenarioWH(t, h, "Automacao Iso A", 3)
	b := novoCenarioWH(t, h, "Automacao Iso B", 3)
	rec := novoReceptor(t)
	ka, kb := chaveAutomacao(t, a, "automacao"), chaveAutomacao(t, b, "automacao")

	if c := cartaoInteg(t, a.c, "zapier"); c["estado"] != "disponivel" || c["categoria"] != "Automação" || c["conector_pronto"] != true {
		t.Fatalf("cartão zapier: %v", c)
	}
	r := ka.do("POST", "/v1/automacao/assinaturas", map[string]any{"plataforma": "zapier", "evento": "venda.criada", "url": rec.URL})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if c := cartaoInteg(t, a.c, "zapier"); c["estado"] != "conectada" || c["conexoes"].(float64) != 1 {
		t.Fatalf("cartão zapier depois de assinar: %v", c)
	}
	if c := cartaoInteg(t, a.c, "make"); c["estado"] != "disponivel" {
		t.Fatalf("o Make não assinou: %v", c)
	}
	var det map[string]any
	rd := a.c.do("GET", "/v1/integracoes/provedores/zapier", nil)
	expect(t, rd, 200)
	rd.JSON(&det)
	if len(det["guia"].([]any)) < 4 || len(det["conexoes_lista"].([]any)) != 1 {
		t.Fatalf("detalhe: %s", rd.Body)
	}
	// a empresa B não vê a assinatura da A, nem no cartão, nem pela API
	if c := cartaoInteg(t, b.c, "zapier"); c["estado"] != "disponivel" || c["conexoes"].(float64) != 0 {
		t.Fatalf("a B viu a assinatura da A: %v", c)
	}
	var lb []map[string]any
	kb.do("GET", "/v1/automacao/assinaturas", nil).JSON(&lb)
	if len(lb) != 0 {
		t.Fatalf("a B listou %v", lb)
	}
	expect(t, kb.do("DELETE", "/v1/automacao/assinaturas/"+id, nil), 404)
	expect(t, kb.do("POST", "/v1/automacao/assinaturas/"+id+"/exemplo", nil), 404)
	expect(t, ka.do("POST", "/v1/automacao/assinaturas/"+id+"/exemplo", nil), 200)
	if rec.pedidos()[0].H.Get("Nitrous-Event-Type") != "venda.criada" {
		t.Fatalf("exemplo: %v", rec.pedidos()[0].H)
	}
}

// Os webhooks são da empresa toda: quem só tem algumas lojas vê o cartão na Central, mas não os nomes das assinaturas nem a
// atividade delas (a tela de Webhooks já o recusa).
func TestAutomacaoCentralSoAlgumasLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Automacao Lojas")
	preparaWebhooks(t, h, 3)
	rec := novoReceptor(t)
	k := chaveAutomacao(t, cenarioWH{c: x.admin}, "automacao")
	r := k.do("POST", "/v1/automacao/assinaturas", map[string]any{"plataforma": "zapier", "evento": "venda.criada", "url": rec.URL})
	expect(t, r, 201)
	expect(t, k.do("POST", "/v1/automacao/assinaturas/"+r.M()["id"].(string)+"/exemplo", nil), 200)

	perms := []string{"integracoes.ver", "config.webhooks"}
	for _, c := range []struct {
		usuario *client
		quantos int
	}{
		{usuarioComLojas(t, h, x.admin, "Auto So A", perms, []string{x.lojaA}), 0},
		{usuarioComLojas(t, h, x.admin, "Auto Ambas", perms, []string{x.lojaA, x.lojaB}), 1},
	} {
		var det map[string]any
		rd := c.usuario.do("GET", "/v1/integracoes/provedores/zapier", nil)
		expect(t, rd, 200)
		rd.JSON(&det)
		var atividade map[string]any
		ra := c.usuario.do("GET", "/v1/integracoes/provedores/zapier/atividade", nil)
		expect(t, ra, 200)
		ra.JSON(&atividade)
		if len(det["conexoes_lista"].([]any)) != c.quantos || len(det["atividade"].([]any)) != c.quantos || len(atividade["items"].([]any)) != c.quantos {
			t.Fatalf("com %d esperada(s): %s / %s", c.quantos, rd.Body, ra.Body)
		}
	}
}

// Limite de assinaturas de automação por empresa: o resto dos 50 webhooks fica para os cadastrados à mão.
func TestAutomacaoLimiteDeAssinaturas(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Automacao Limite", 3)
	rec := novoReceptor(t)
	k := chaveAutomacao(t, x, "automacao")
	for i := 0; i < 30; i++ {
		expect(t, k.do("POST", "/v1/automacao/assinaturas", map[string]any{"plataforma": "n8n", "evento": "cliente.criado", "url": rec.URL + "/" + strconv.Itoa(i)}), 201)
	}
	expect(t, k.do("POST", "/v1/automacao/assinaturas", map[string]any{"plataforma": "n8n", "evento": "cliente.criado", "url": rec.URL}), 409)
	x.criar(t, rec.URL, "*") // o manual ainda cabe
}
