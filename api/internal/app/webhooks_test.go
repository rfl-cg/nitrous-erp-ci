package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/webhooks"
)

// ---------- receptor de teste ----------

type pedidoWH struct {
	H     http.Header
	Corpo []byte
}

// receptor é o servidor que recebe os webhooks nos testes: guarda cada chamada e responde como mandarem.
type receptor struct {
	*httptest.Server
	mu       sync.Mutex
	reqs     []pedidoWH
	status   int
	atraso   time.Duration
	redirect string
	grande   bool
}

func novoReceptor(t *testing.T) *receptor {
	t.Helper()
	r := &receptor{status: 200}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		corpo, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.reqs = append(r.reqs, pedidoWH{H: req.Header.Clone(), Corpo: corpo})
		status, atraso, redirect, grande := r.status, r.atraso, r.redirect, r.grande
		r.mu.Unlock()
		if atraso > 0 {
			time.Sleep(atraso) // espera:ok o atraso é a latência do destino falso, escolhida pelo teste
		}
		if redirect != "" {
			http.Redirect(w, req, redirect, http.StatusFound)
			return
		}
		w.WriteHeader(status)
		if grande {
			w.Write([]byte(strings.Repeat("x", 1<<20)))
			return
		}
		w.Write([]byte("recebido"))
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receptor) pedidos() []pedidoWH {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]pedidoWH(nil), r.reqs...)
}

func (r *receptor) responder(status int) { r.mu.Lock(); r.status = status; r.mu.Unlock() }

// ---------- cenário ----------

type cenarioWH struct {
	c      *client
	email  string
	tenant uuid.UUID
	loja   string
}

func novoCenarioWH(t *testing.T, h *harness, nome string, maxTentativas int) cenarioWH {
	t.Helper()
	c, email := h.empresa(nome)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	x := cenarioWH{c: c, email: email, tenant: tenantDe(t, h, email), loja: me["loja_atual"].(map[string]any)["id"].(string)}
	preparaWebhooks(t, h, maxTentativas)
	return x
}

// preparaWebhooks deixa o despachante rápido (sem espera) e limpa os eventos; o ambiente de teste aceita http local.
func preparaWebhooks(t *testing.T, h *harness, maxTentativas int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE eventos CASCADE`); err != nil {
		t.Fatal(err)
	}
	h.app.Eventos.Cfg = eventos.Config{Lote: 50, Limite: 10 * time.Second, Reserva: time.Minute, MaxTentativas: maxTentativas, Espera: func(int) time.Duration { return 0 }}
	h.app.Webhooks.Configurar(false)
	t.Cleanup(func() { h.app.Webhooks.Configurar(false); h.app.Webhooks.DefinirLimite(webhooks.LimiteEnvio) })
}

type whCriado struct {
	ID      string
	Segredo string
}

func (x cenarioWH) criar(t *testing.T, url string, evs ...string) whCriado {
	t.Helper()
	return x.criarCom(t, map[string]any{"nome": "Webhook " + strconv.Itoa(int(seq.Add(1))), "url": url, "eventos": evs})
}

func (x cenarioWH) criarCom(t *testing.T, corpo map[string]any) whCriado {
	t.Helper()
	r := x.c.do("POST", "/v1/webhooks", corpo)
	expect(t, r, 201)
	m := r.M()
	seg, _ := m["segredo"].(string)
	if !strings.HasPrefix(seg, "whsec_") {
		t.Fatalf("o segredo deveria vir na criação: %s", r.Body)
	}
	return whCriado{ID: m["webhook"].(map[string]any)["id"].(string), Segredo: seg}
}

func (x cenarioWH) obter(t *testing.T, id string) map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/webhooks/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func (x cenarioWH) entregas(t *testing.T, id, query string) []map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/webhooks/"+id+"/entregas"+query, nil)
	expect(t, r, 200)
	var p struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&p)
	return p.Items
}

func (x cenarioWH) publicar(t *testing.T, h *harness, tipo string, agregado uuid.UUID) {
	t.Helper()
	publicar(t, h, x.tenant, agregado, tipo, 1)
}

func eventoIDDe(t *testing.T, h *harness, agregado uuid.UUID, tipo string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM eventos WHERE agregado_id = $1 AND tipo = $2 ORDER BY seq DESC LIMIT 1`, agregado, tipo).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// ---------- testes ----------

// Cadastro: o segredo só aparece na criação, fica cifrado no banco e a lista nunca o devolve; validações do formulário.
func TestWebhooksCadastro(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks Cadastro", 3)
	rec := novoReceptor(t)

	w := x.criar(t, rec.URL, "nota.*", "venda.criada", "pagamento.baixado")
	lista := x.c.do("GET", "/v1/webhooks", nil)
	expect(t, lista, 200)
	for _, corpo := range []string{string(lista.Body), string(x.c.do("GET", "/v1/webhooks/"+w.ID, nil).Body)} {
		if strings.Contains(corpo, w.Segredo) || strings.Contains(corpo, "segredo_cifrado") {
			t.Fatalf("a API devolveu o segredo depois da criação: %s", corpo)
		}
	}
	got := x.obter(t, w.ID)
	if got["segredo_dica"] != w.Segredo[len(w.Segredo)-4:] || got["situacao"] != "ativo" || got["versao"].(float64) != 1 || got["desliga_em"].(float64) != 20 {
		t.Fatalf("cadastro: %v", got)
	}
	evs := got["eventos"].([]any)
	if len(evs) != 3 || evs[0] != "nota.*" || evs[1] != "pagamento.baixado" {
		t.Fatalf("eventos (ordenados): %v", evs)
	}

	// no banco o segredo está cifrado (e preso a esta empresa e este webhook)
	var cif []byte
	var dica string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT segredo_cifrado, segredo_dica FROM webhooks WHERE id = $1`, w.ID).Scan(&cif, &dica); err != nil {
		t.Fatal(err)
	}
	if len(cif) < 30 || strings.Contains(string(cif), "whsec_") || strings.Contains(string(cif), w.Segredo[6:20]) {
		t.Fatalf("o segredo não está cifrado: %q", cif)
	}

	// validação
	ruim := func(corpo map[string]any, campo string) {
		t.Helper()
		r := x.c.do("POST", "/v1/webhooks", corpo)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), campo) {
			t.Fatalf("o erro deveria citar %q: %s", campo, r.Body)
		}
	}
	ruim(map[string]any{"nome": "A", "url": "ftp://exemplo.com/x", "eventos": []string{"venda.criada"}}, "https")
	ruim(map[string]any{"nome": "A", "url": rec.URL, "eventos": []string{"evento.inexistente"}}, "eventos")
	ruim(map[string]any{"nome": "A", "url": rec.URL, "eventos": []string{"webhook.desligado"}}, "eventos")
	ruim(map[string]any{"nome": "A", "url": rec.URL, "eventos": []string{"cobranca.passo"}}, "eventos")
	ruim(map[string]any{"nome": "A", "url": rec.URL, "eventos": []string{"foo.*"}}, "eventos")
	ruim(map[string]any{"nome": "  ", "url": rec.URL, "eventos": []string{"venda.criada"}}, "nome")
	// DUP-70: o detector comum de caractere de controle (inclui os invisíveis de formatação)
	ruim(map[string]any{"nome": "Web\u202ehook", "url": rec.URL, "eventos": []string{"venda.criada"}}, "nome")
	ruim(map[string]any{"nome": "A", "url": rec.URL + "/a\u200bb", "eventos": []string{"venda.criada"}}, "url")
	ruim(map[string]any{"nome": "A", "url": rec.URL, "loja_id": uuid.NewString(), "eventos": []string{"venda.criada"}}, "loja_id")
	expect(t, x.c.do("POST", "/v1/webhooks", map[string]any{"nome": "A", "url": rec.URL, "eventos": []string{}}), 422)

	// todos os eventos = «*»; a lista de tipos exclui os internos
	todos := x.criar(t, rec.URL, "*", "venda.criada")
	if e := x.obter(t, todos.ID)["eventos"].([]any); len(e) != 1 || e[0] != "*" {
		t.Fatalf("«*» absorve o resto: %v", e)
	}
	var tipos []map[string]any
	x.c.do("GET", "/v1/webhooks/eventos", nil).JSON(&tipos)
	if len(tipos) < 40 {
		t.Fatalf("tipos: %d", len(tipos))
	}
	for _, tp := range tipos {
		if s := tp["tipo"].(string); s == "cobranca.passo" || strings.HasPrefix(s, "webhook.") {
			t.Fatalf("tipo interno oferecido: %s", s)
		}
	}

	// editar não mexe no segredo; pausar e religar
	r := x.c.do("PUT", "/v1/webhooks/"+w.ID, map[string]any{"nome": "Renomeado", "url": rec.URL + "/novo", "loja_id": x.loja, "eventos": []string{"venda.*"}, "versao": 1})
	expect(t, r, 200)
	if m := r.M(); m["nome"] != "Renomeado" || m["loja_id"] != x.loja || m["segredo_dica"] != dica {
		t.Fatalf("edição: %v", m)
	}
	r = x.c.do("POST", "/v1/webhooks/"+w.ID+"/pausar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "pausado" || r.M()["ativo"] != false {
		t.Fatalf("pausar: %s", r.Body)
	}
	r = x.c.do("POST", "/v1/webhooks/"+w.ID+"/religar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "ativo" {
		t.Fatalf("religar: %s", r.Body)
	}
	expect(t, x.c.do("DELETE", "/v1/webhooks/"+w.ID, nil), 204)
	expect(t, x.c.do("GET", "/v1/webhooks/"+w.ID, nil), 404)
	expect(t, x.c.do("PUT", "/v1/webhooks/"+uuid.NewString(), map[string]any{"nome": "A", "url": rec.URL, "eventos": []string{"venda.criada"}}), 404)
	// o segredo nunca vai para a auditoria
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'webhook' AND dados::text LIKE '%whsec_%'`).Scan(&n)
	if n != 0 {
		t.Fatal("segredo na auditoria")
	}
}

// Permissão própria, e quem só acessa algumas lojas não gerencia (webhook é da empresa toda).
func TestWebhooksPermissoes(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Webhooks Permissoes")
	preparaWebhooks(t, h, 3)
	rec := novoReceptor(t)
	corpo := map[string]any{"nome": "A", "url": rec.URL, "eventos": []string{"venda.criada"}}

	sem := usuarioComLojas(t, h, x.admin, "Webhooks Sem", gruposAmplos, []string{x.lojaA, x.lojaB})
	expect(t, sem.do("GET", "/v1/webhooks", nil), 403)
	expect(t, sem.do("POST", "/v1/webhooks", corpo), 403)
	expect(t, sem.do("GET", "/v1/webhooks/eventos", nil), 403)

	restrito := usuarioComLojas(t, h, x.admin, "Webhooks Restrito", append(append([]string{}, gruposAmplos...), "config.webhooks"), []string{x.lojaA})
	expect(t, restrito.do("GET", "/v1/webhooks", nil), 403)
	expect(t, restrito.do("POST", "/v1/webhooks", corpo), 403)

	todas := usuarioComLojas(t, h, x.admin, "Webhooks Todas", []string{"config.webhooks"}, []string{x.lojaA, x.lojaB})
	r := todas.do("POST", "/v1/webhooks", corpo)
	expect(t, r, 201)
	id := r.M()["webhook"].(map[string]any)["id"].(string)
	expect(t, todas.do("GET", "/v1/webhooks", nil), 200)
	expect(t, restrito.do("POST", "/v1/webhooks/"+id+"/pausar", nil), 403)
	expect(t, sem.do("POST", "/v1/webhooks/"+id+"/teste", nil), 403)
	expect(t, sem.do("GET", "/v1/webhooks/"+id+"/entregas", nil), 403)

	// o administrador tem a permissão por causa do «*»; a permissão aparece no catálogo da tela de grupos
	expect(t, x.admin.do("GET", "/v1/webhooks", nil), 200)
}

// MCP: as ferramentas existem, mas a chave de API (escopos mcp:read/mcp:write) não traz config.webhooks.
func TestWebhooksMCP(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks MCP", 3)
	s := h.sessaoMCP(t, x.c, "mcp:read", "mcp:write")
	ferramentas, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	achou := map[string]bool{}
	for _, f := range ferramentas.Tools {
		achou[f.Name] = true
	}
	for _, n := range []string{"listar_webhooks", "listar_entregas_webhook", "criar_webhook", "desligar_webhook"} {
		if !achou[n] {
			t.Errorf("ferramenta %s não registrada", n)
		}
	}
	// MCP-37: o escopo mcp:read leva config.webhooks.ver, que só lê (sem o segredo e com o endereço só até o servidor);
	// cadastrar e desligar continuam fora, e a chave só com mcp:write não lê nem grava.
	w := x.criar(t, novoReceptor(t).URL+"/caminho-com-token", "venda.*")
	chama := func(s *mcp.ClientSession, nome string, args map[string]any) (ok bool, texto string) {
		t.Helper()
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil || res == nil {
			return false, ""
		}
		return !res.IsError, textoMCP(res)
	}
	criar := map[string]any{"nome": "x", "url": "https://exemplo.com/x", "eventos": []string{"*"}}
	lista := map[string]any{}
	entregas := map[string]any{"webhook_id": w.ID}
	ok, texto := chama(s, "listar_webhooks", lista)
	if !ok || !strings.Contains(texto, w.ID) || strings.Contains(texto, w.Segredo) || strings.Contains(texto, "caminho-com-token") {
		t.Errorf("listar_webhooks pela chave que lê: %v %s", ok, texto)
	}
	if ok, texto := chama(s, "listar_entregas_webhook", entregas); !ok {
		t.Errorf("listar_entregas_webhook pela chave que lê: %s", texto)
	}
	for nome, args := range map[string]map[string]any{"criar_webhook": criar, "desligar_webhook": entregas} {
		if ok, texto := chama(s, nome, args); ok {
			t.Errorf("%s: a chave padrão não deveria gravar webhooks: %s", nome, texto)
		}
	}
	soGrava := h.sessaoMCPNome(t, x.c, "Só grava webhooks", "mcp:write")
	for nome, args := range map[string]map[string]any{"listar_webhooks": lista, "listar_entregas_webhook": entregas, "criar_webhook": criar, "desligar_webhook": entregas} {
		if ok, texto := chama(soGrava, nome, args); ok {
			t.Errorf("%s: a chave só com mcp:write não deveria ter acesso aos webhooks: %s", nome, texto)
		}
	}
	var depois []map[string]any
	x.c.do("GET", "/v1/webhooks", nil).JSON(&depois)
	if len(depois) != 1 {
		t.Errorf("nenhum webhook novo pelo agente: %v", depois)
	}
}

// Entrega assinada: cabeçalhos, HMAC conferido como o receptor faz, corpo = envelope, histórico, e uma entrega só por
// evento e webhook (reprocessar o evento não repete o envio).
func TestWebhooksEntregaAssinada(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks Entrega", 3)
	rec := novoReceptor(t)
	w := x.criar(t, rec.URL, "venda.*")

	agg, outro := uuid.New(), uuid.New()
	x.publicar(t, h, eventos.VendaCriada, agg)
	x.publicar(t, h, eventos.ClienteCriado, outro) // não assinado
	rodadas(t, h, 1)

	reqs := rec.pedidos()
	if len(reqs) != 1 {
		t.Fatalf("o receptor deveria receber 1 chamada, recebeu %d", len(reqs))
	}
	p := reqs[0]
	eid := eventoIDDe(t, h, agg, eventos.VendaCriada)
	if p.H.Get("Nitrous-Event-Id") != eid || p.H.Get("Nitrous-Event-Type") != "venda.criada" || p.H.Get("Nitrous-Delivery-Attempt") != "1" ||
		p.H.Get("Content-Type") != "application/json" || !strings.HasPrefix(p.H.Get("User-Agent"), "Nitrous-Webhooks") {
		t.Fatalf("cabeçalhos: %v", p.H)
	}
	if err := webhooks.Conferir(p.H.Get("Nitrous-Signature"), p.Corpo, w.Segredo, time.Now()); err != nil {
		t.Fatalf("o receptor não conseguiu conferir a assinatura: %v", err)
	}
	if err := webhooks.Conferir(p.H.Get("Nitrous-Signature"), p.Corpo, "whsec_errado", time.Now()); err == nil {
		t.Fatal("outro segredo não pode conferir")
	}
	var env map[string]any
	if err := json.Unmarshal(p.Corpo, &env); err != nil {
		t.Fatal(err)
	}
	carga := env["carga"].(map[string]any)
	if env["id"] != eid || env["tipo"] != "venda.criada" || env["versao"].(float64) != 1 || env["agregado"] != "pedido" || env["agregado_id"] != agg.String() ||
		env["canal"] == nil || env["ocorrido_em"] == nil || env["seq"] == nil || carga["id"] != agg.String() {
		t.Fatalf("envelope: %s", p.Corpo)
	}

	// histórico
	l := x.entregas(t, w.ID, "")
	if len(l) != 1 || l[0]["estado"] != "entregue" || l[0]["tentativas"].(float64) != 1 || l[0]["resposta_status"].(float64) != 200 || l[0]["evento_id"] != eid ||
		l[0]["max_tentativas"].(float64) != 3 || l[0]["latencia_ms"] == nil {
		t.Fatalf("histórico: %v", l)
	}
	r := x.c.do("GET", "/v1/webhooks/"+w.ID+"/entregas/"+l[0]["id"].(string), nil)
	expect(t, r, 200)
	if d := r.M(); d["corpo"] != string(p.Corpo) || d["destino"] != rec.URL || d["resposta_trecho"] != "recebido" || strings.Contains(string(r.Body), w.Segredo) {
		t.Fatalf("detalhe: %s", r.Body)
	}
	if got := x.obter(t, w.ID); got["falhas_seguidas"].(float64) != 0 || got["entregas_7d"].(float64) != 1 || got["sucesso_7d_pct"].(float64) != 100 || got["ultimo_sucesso_em"] == nil {
		t.Fatalf("resumo: %v", got)
	}

	// o despachante reprocessa o mesmo evento: já entregue a este webhook, não chama de novo
	if ok, err := h.app.Eventos.Reenviar(context.Background(), uuid.MustParse(eid), "webhooks"); err != nil || !ok {
		t.Fatalf("reenviar no despachante: %v %v", ok, err)
	}
	rodadas(t, h, 2)
	if n := len(rec.pedidos()); n != 1 {
		t.Fatalf("a entrega foi repetida: %d chamadas", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE webhook_id = $1`, w.ID); n != 1 {
		t.Fatalf("deveria haver uma entrega por evento e webhook: %d", n)
	}
	// e o banco impede a duplicata
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_id, evento_tipo) VALUES ($1, $2, $3, $4, 'venda.criada')`, uuid.New(), x.tenant, w.ID, eid); err == nil {
		t.Fatal("a entrega duplicada (evento + webhook) deveria ser barrada")
	}
}

// Vários webhooks no mesmo evento: o que falha não faz repetir o envio ao que já recebeu; e o filtro por loja vale.
func TestWebhooksVariosDestinosEFiltroDeLoja(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks Varios", 4)
	bom, ruim := novoReceptor(t), novoReceptor(t)
	ruim.responder(500)
	x.criar(t, bom.URL, "venda.*")
	wRuim := x.criar(t, ruim.URL, "*")
	daLoja, outraLoja := novoReceptor(t), novoReceptor(t)
	x.criarCom(t, map[string]any{"nome": "Da loja", "url": daLoja.URL, "loja_id": x.loja, "eventos": []string{"venda.*"}})
	// a loja de outra empresa/inexistente não entra
	expect(t, x.c.do("POST", "/v1/webhooks", map[string]any{"nome": "X", "url": outraLoja.URL, "loja_id": uuid.NewString(), "eventos": []string{"venda.*"}}), 422)

	agg := uuid.New()
	x.publicar(t, h, eventos.VendaCriada, agg) // sem loja (publicado fora de uma sessão)
	rodadas(t, h, 1)
	if len(bom.pedidos()) != 1 || len(ruim.pedidos()) != 1 {
		t.Fatalf("1ª rodada: bom=%d ruim=%d", len(bom.pedidos()), len(ruim.pedidos()))
	}
	if len(daLoja.pedidos()) != 0 {
		t.Fatal("o webhook de uma loja não recebe evento sem loja")
	}
	rodadas(t, h, 2) // o evento volta à fila por causa do que falhou; quem já recebeu não recebe de novo
	if len(bom.pedidos()) != 1 {
		t.Fatalf("o webhook que já recebeu foi chamado de novo: %d", len(bom.pedidos()))
	}
	if n := len(ruim.pedidos()); n != 3 {
		t.Fatalf("o que falhou deveria ter 3 tentativas, teve %d", n)
	}
	for i, p := range ruim.pedidos() {
		if p.H.Get("Nitrous-Delivery-Attempt") != strconv.Itoa(i+1) || p.H.Get("Nitrous-Event-Id") != eventoIDDe(t, h, agg, eventos.VendaCriada) {
			t.Fatalf("tentativa %d: %v", i+1, p.H)
		}
	}

	// evento COM loja: chega ao webhook da loja
	txEmpresa(t, h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		l := uuid.MustParse(x.loja)
		return eventos.PublicarNaLoja(ctx, tx, eventos.VendaCriada, uuid.New(), &l, map[string]any{"id": "x"})
	})
	rodadas(t, h, 1)
	if len(daLoja.pedidos()) != 1 {
		t.Fatalf("o webhook da loja deveria receber o evento da loja: %d", len(daLoja.pedidos()))
	}
	_ = wRuim
}

// Repetição com espera crescente, limite de tentativas, «falhou» sem travar o resto e reenvio manual com o mesmo id.
func TestWebhooksRepeticaoEReenvio(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks Repeticao", 3)
	rec := novoReceptor(t)
	rec.responder(503)
	w := x.criar(t, rec.URL, "venda.*")
	agg := uuid.New()
	h.app.Eventos.Cfg.Espera = func(n int) time.Duration { return time.Duration(n) * time.Hour }

	x.publicar(t, h, eventos.VendaCriada, agg)
	rodadas(t, h, 1)
	l := x.entregas(t, w.ID, "")
	if len(l) != 1 || l[0]["estado"] != "pendente" || l[0]["tentativas"].(float64) != 1 || l[0]["resposta_status"].(float64) != 503 || !strings.Contains(l[0]["erro"].(string), "503") {
		t.Fatalf("1ª tentativa: %v", l)
	}
	proxima, err := time.Parse(time.RFC3339, l[0]["proxima_em"].(string))
	if err != nil || proxima.Before(time.Now().Add(55*time.Minute)) || proxima.After(time.Now().Add(65*time.Minute)) {
		t.Fatalf("a próxima tentativa deveria ser em ~1 h (espera do despachante): %v %v", proxima, err)
	}
	if got := x.obter(t, w.ID); got["situacao"] != "com_falhas" || got["falhas_seguidas"].(float64) != 0 {
		t.Fatalf("falhando mas ainda tentando: %v", got)
	}
	rodadas(t, h, 1)
	if len(rec.pedidos()) != 1 {
		t.Fatal("antes da hora não pode tentar de novo")
	}
	// passa o tempo
	h.db.Sys.Exec(context.Background(), `UPDATE evento_entregas SET proxima_em = now() WHERE consumidor = 'webhooks'`)
	rodadas(t, h, 1)
	if reqs := rec.pedidos(); len(reqs) != 2 || reqs[1].H.Get("Nitrous-Delivery-Attempt") != "2" {
		t.Fatalf("2ª tentativa: %d", len(rec.pedidos()))
	}
	// a 3ª é a última: vira «falhou» e libera o resto
	h.app.Eventos.Cfg.Espera = func(int) time.Duration { return 0 }
	h.db.Sys.Exec(context.Background(), `UPDATE evento_entregas SET proxima_em = now() WHERE consumidor = 'webhooks'`)
	rodadas(t, h, 1)
	l = x.entregas(t, w.ID, "")
	if len(rec.pedidos()) != 3 || l[0]["estado"] != "falhou" || l[0]["tentativas"].(float64) != 3 || l[0]["proxima_em"] != nil {
		t.Fatalf("desistência: %d chamadas, %v", len(rec.pedidos()), l)
	}
	if contar(t, h, `SELECT count(*) FROM evento_entregas WHERE consumidor = 'webhooks' AND estado = 'falhou'`) != 1 {
		t.Fatal("a entrega do despachante deveria estar «falhou»")
	}
	if got := x.obter(t, w.ID); got["falhas_seguidas"].(float64) != 1 || got["situacao"] != "com_falhas" || got["sucesso_7d_pct"].(float64) != 0 {
		t.Fatalf("depois de desistir: %v", got)
	}
	if f := x.entregas(t, w.ID, "?apenas_falhas=true"); len(f) != 1 {
		t.Fatalf("filtro «só falhas»: %v", f)
	}

	// o agregado não trava: o evento seguinte é tentado
	x.publicar(t, h, eventos.VendaAtualizada, agg)
	rodadas(t, h, 1)
	if len(rec.pedidos()) != 4 {
		t.Fatalf("o evento seguinte deveria ser tentado: %d", len(rec.pedidos()))
	}

	// o receptor volta; «Reenviar» usa o mesmo id de evento, tentativas zeradas
	rec.responder(200)
	falhou := l[0]["id"].(string)
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/entregas/"+falhou+"/reenviar", nil), 202)
	rodadas(t, h, 1)
	reqs := rec.pedidos()
	ultimo := reqs[len(reqs)-1]
	if len(reqs) != 5 || ultimo.H.Get("Nitrous-Delivery-Attempt") != "1" || ultimo.H.Get("Nitrous-Event-Id") != eventoIDDe(t, h, agg, eventos.VendaCriada) {
		t.Fatalf("reenvio: %d chamadas, %v", len(reqs), ultimo.H)
	}
	r := x.c.do("GET", "/v1/webhooks/"+w.ID+"/entregas/"+falhou, nil)
	expect(t, r, 200)
	if r.M()["estado"] != "entregue" || r.M()["tentativas"].(float64) != 1 {
		t.Fatalf("depois do reenvio: %s", r.Body)
	}
	if got := x.obter(t, w.ID); got["falhas_seguidas"].(float64) != 0 {
		t.Fatalf("o sucesso zera as falhas seguidas: %v", got)
	}

	// reenviar o que não existe, o teste e com o webhook pausado
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/entregas/"+uuid.NewString()+"/reenviar", nil), 404)
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/pausar", nil), 200)
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/entregas/"+falhou+"/reenviar", nil), 409)
}

// Desliga sozinho depois de 20 desistências seguidas (ou 3 dias só com falha), avisa o administrador por e-mail, publica o
// evento e só volta a enviar quando religado manualmente.
func TestWebhooksDesligaAposFalhas(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks Desliga", 1)
	rec := novoReceptor(t)
	rec.responder(500)
	w := x.criar(t, rec.URL, "venda.*")
	memoria := h.app.Mail.(*mail.Memoria)

	// 19 desistências seguidas já registradas: a 20ª desliga
	h.db.Sys.Exec(context.Background(), `UPDATE webhooks SET falhas_seguidas = 19 WHERE id = $1`, w.ID)
	agg := uuid.New()
	x.publicar(t, h, eventos.VendaCriada, agg)
	rodadas(t, h, 1)
	got := x.obter(t, w.ID)
	if got["situacao"] != "desligado" || got["ativo"] != false || got["desligado_em"] == nil || !strings.Contains(got["desligado_motivo"].(string), "20") {
		t.Fatalf("deveria estar desligado: %v", got)
	}
	var achouEmail bool
	for _, m := range memoria.Todas() {
		if m.Para == x.email && strings.Contains(m.Assunto, "desativado") && strings.Contains(m.Corpo, "/configuracoes/webhooks") && !strings.Contains(m.Corpo, w.Segredo) {
			achouEmail = true
		}
	}
	if !achouEmail {
		t.Fatalf("o administrador deveria receber o e-mail: %+v", memoria.Todas())
	}
	if contar(t, h, `SELECT count(*) FROM eventos WHERE tipo = 'webhook.desligado' AND agregado_id = $1`, w.ID) != 1 {
		t.Fatal("o evento webhook.desligado deveria ser publicado")
	}
	// desligado: não recebe mais nada
	antes := len(rec.pedidos())
	x.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)
	if len(rec.pedidos()) != antes {
		t.Fatal("webhook desligado recebeu evento")
	}
	// religar é manual e zera a contagem
	r := x.c.do("POST", "/v1/webhooks/"+w.ID+"/religar", nil)
	expect(t, r, 200)
	if m := r.M(); m["ativo"] != true || m["falhas_seguidas"].(float64) != 0 || m["desligado_em"] != nil {
		t.Fatalf("religar: %s", r.Body)
	}
	rec.responder(200)
	x.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)
	if len(rec.pedidos()) != antes+1 {
		t.Fatal("religado, deveria voltar a receber")
	}

	// 3 dias só com falha: uma falha qualquer (mesmo sem desistir) desliga
	rec.responder(500)
	h.app.Eventos.Cfg.MaxTentativas = 5
	h.db.Sys.Exec(context.Background(), `UPDATE webhooks SET primeira_falha_em = now() - interval '4 days', falhas_seguidas = 2 WHERE id = $1`, w.ID)
	x.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)
	got = x.obter(t, w.ID)
	if got["situacao"] != "desligado" || !strings.Contains(got["desligado_motivo"].(string), "3 dias") {
		t.Fatalf("3 dias só com falha: %v", got)
	}
	// as entregas que esperavam nova tentativa foram canceladas (e podem ser reenviadas depois de religar)
	if contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE webhook_id = $1 AND estado = 'pendente'`, w.ID) != 0 {
		t.Fatal("sobrou entrega pendente num webhook desligado")
	}
	if contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE webhook_id = $1 AND estado = 'cancelada'`, w.ID) == 0 {
		t.Fatal("a entrega que esperava deveria ter sido cancelada")
	}
}

// SSRF: só https (http só fora de produção), nada de endereço interno, metadados de nuvem, usuário na URL ou porta de serviço;
// a conexão é conferida a cada tentativa e redirecionamentos não são seguidos.
func TestWebhooksSSRF(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks SSRF", 3)
	rec := novoReceptor(t)
	corpo := func(u string) map[string]any {
		return map[string]any{"nome": "SSRF", "url": u, "eventos": []string{"venda.criada"}}
	}

	// produção
	h.app.Webhooks.Configurar(true)
	for _, u := range []string{"http://api.exemplo.com/x", "https://localhost/x", "https://app.localhost/x", "https://127.0.0.1/x", "https://127.1.2.3:8443/x", "https://10.0.0.1/x",
		"https://192.168.0.10/x", "https://172.16.5.5/x", "https://169.254.169.254/latest/meta-data/", "https://[::1]/x", "https://[::ffff:127.0.0.1]/x", "https://[fe80::1]/x",
		"https://[fd00:ec2::254]/x", "https://0.0.0.0/x", "https://100.64.0.1/x", "https://user:senha@8.8.8.8/x", "https://8.8.8.8:22/x", "https://8.8.8.8:6379/x",
		"https://intranet/x", "https://servidor.internal/x", "ftp://8.8.8.8/x", "javascript:alert(1)", "https:///x", "//8.8.8.8/x", "8.8.8.8", "https://8.8.8.8/x#frag"} {
		r := x.c.do("POST", "/v1/webhooks", corpo(u))
		if r.Status != 422 {
			t.Errorf("%s: esperava 422, veio %d %s", u, r.Status, r.Body)
		}
	}
	expect(t, x.c.do("POST", "/v1/webhooks", corpo("https://8.8.8.8/hooks/nitrous")), 201) // público, sem DNS

	// desenvolvimento: aceita http e rede local, mas metadados de nuvem e endereços não roteáveis continuam proibidos
	h.app.Webhooks.Configurar(false)
	expect(t, x.c.do("POST", "/v1/webhooks", corpo("http://localhost:9999/x")), 201)
	expect(t, x.c.do("POST", "/v1/webhooks", corpo(rec.URL)), 201)
	for _, u := range []string{"http://169.254.169.254/latest/", "https://[fd00:ec2::254]/", "http://0.0.0.0:80/", "ftp://127.0.0.1/"} {
		if r := x.c.do("POST", "/v1/webhooks", corpo(u)); r.Status != 422 {
			t.Errorf("dev %s: esperava 422, veio %d", u, r.Status)
		}
	}

	// só o webhook do teste de entrega fica: os de cima não podem tentar a rede de verdade
	var todos []map[string]any
	x.c.do("GET", "/v1/webhooks", nil).JSON(&todos)
	for _, w := range todos {
		expect(t, x.c.do("DELETE", "/v1/webhooks/"+w["id"].(string), nil), 204)
	}

	// o destino é conferido de novo a cada tentativa: cadastrado em desenvolvimento, bloqueado quando o modo de produção liga
	w := x.criar(t, rec.URL, "venda.*")
	h.app.Webhooks.Configurar(true)
	agg := uuid.New()
	x.publicar(t, h, eventos.VendaCriada, agg)
	rodadas(t, h, 1)
	if len(rec.pedidos()) != 0 {
		t.Fatal("o servidor local recebeu a chamada em modo de produção")
	}
	l := x.entregas(t, w.ID, "")
	if len(l) != 1 || l[0]["estado"] != "pendente" || !strings.Contains(l[0]["erro"].(string), "bloqueado") || l[0]["resposta_status"] != nil {
		t.Fatalf("a entrega deveria falhar como bloqueada: %v", l)
	}

	// sem redirecionamento: 302 é erro, o destino final nunca é chamado
	h.app.Webhooks.Configurar(false)
	final := novoReceptor(t)
	rec.mu.Lock()
	rec.redirect = final.URL
	rec.mu.Unlock()
	h.db.Sys.Exec(context.Background(), `UPDATE evento_entregas SET proxima_em = now() WHERE consumidor = 'webhooks'`)
	rodadas(t, h, 1)
	l = x.entregas(t, w.ID, "")
	if len(final.pedidos()) != 0 || len(rec.pedidos()) != 1 || l[0]["resposta_status"].(float64) != 302 || !strings.Contains(l[0]["erro"].(string), "redirecionamento") {
		t.Fatalf("redirecionamento: final=%d origem=%d %v", len(final.pedidos()), len(rec.pedidos()), l)
	}
}

// «Enviar teste», giro do segredo (as duas assinaturas por 24 h), resposta enorme limitada e tempo limite.
func TestWebhooksTesteSegredoELimites(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks Teste", 3)
	rec := novoReceptor(t)
	w := x.criar(t, rec.URL, "venda.*")

	r := x.c.do("POST", "/v1/webhooks/"+w.ID+"/teste", nil)
	expect(t, r, 200)
	if m := r.M(); m["entregue"] != true || m["resposta_status"].(float64) != 200 || m["entrega"].(map[string]any)["teste"] != true {
		t.Fatalf("teste: %s", r.Body)
	}
	p := rec.pedidos()[0]
	if p.H.Get("Nitrous-Event-Type") != "webhook.teste" || webhooks.Conferir(p.H.Get("Nitrous-Signature"), p.Corpo, w.Segredo, time.Now()) != nil {
		t.Fatalf("o teste deveria ir assinado: %v", p.H)
	}
	if contar(t, h, `SELECT count(*) FROM eventos`) != 0 {
		t.Fatal("o teste não passa pela base de eventos")
	}
	l := x.entregas(t, w.ID, "")
	if len(l) != 1 || l[0]["teste"] != true || l[0]["evento_tipo"] != "webhook.teste" {
		t.Fatalf("histórico do teste: %v", l)
	}
	expect(t, x.c.do("POST", "/v1/webhooks/"+w.ID+"/entregas/"+l[0]["id"].(string)+"/reenviar", nil), 422)
	if got := x.obter(t, w.ID); got["entregas_7d"].(float64) != 0 || got["falhas_seguidas"].(float64) != 0 {
		t.Fatalf("o teste não conta nas estatísticas: %v", got)
	}

	// resposta de 1 MB: só o começo vai para o histórico
	rec.mu.Lock()
	rec.grande = true
	rec.mu.Unlock()
	r = x.c.do("POST", "/v1/webhooks/"+w.ID+"/teste", nil)
	expect(t, r, 200)
	if tr := r.M()["entrega"].(map[string]any)["resposta_trecho"].(string); len(tr) != 2000 {
		t.Fatalf("o trecho da resposta deveria ter 2000 bytes: %d", len(tr))
	}
	rec.mu.Lock()
	rec.grande = false
	rec.mu.Unlock()

	// tempo limite
	h.app.Webhooks.DefinirLimite(300 * time.Millisecond)
	rec.mu.Lock()
	rec.atraso = 1500 * time.Millisecond
	rec.mu.Unlock()
	r = x.c.do("POST", "/v1/webhooks/"+w.ID+"/teste", nil)
	expect(t, r, 200)
	if m := r.M(); m["entregue"] != false || !strings.Contains(m["erro"].(string), "tempo esgotado") || m["resposta_status"] != nil {
		t.Fatalf("tempo limite: %s", r.Body)
	}
	rec.mu.Lock()
	rec.atraso = 0
	rec.mu.Unlock()
	h.app.Webhooks.DefinirLimite(webhooks.LimiteEnvio)

	// giro do segredo: o novo aparece uma vez; por 24 h vão as duas assinaturas
	r = x.c.do("POST", "/v1/webhooks/"+w.ID+"/segredo", nil)
	expect(t, r, 200)
	novo := r.M()["segredo"].(string)
	if novo == w.Segredo || !strings.HasPrefix(novo, "whsec_") || r.M()["webhook"].(map[string]any)["segredo_anterior_ate"] == nil {
		t.Fatalf("giro: %s", r.Body)
	}
	if strings.Contains(string(x.c.do("GET", "/v1/webhooks/"+w.ID, nil).Body), novo) {
		t.Fatal("o segredo novo não pode reaparecer")
	}
	antes := len(rec.pedidos())
	x.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)
	reqs := rec.pedidos()
	p = reqs[antes]
	if strings.Count(p.H.Get("Nitrous-Signature"), "v1=") != 2 {
		t.Fatalf("durante as 24 h deveriam ir duas assinaturas: %s", p.H.Get("Nitrous-Signature"))
	}
	for _, s := range []string{novo, w.Segredo} {
		if err := webhooks.Conferir(p.H.Get("Nitrous-Signature"), p.Corpo, s, time.Now()); err != nil {
			t.Fatalf("o receptor com o segredo %s…: %v", s[:10], err)
		}
	}
	// vencidas as 24 h, só o novo assina
	h.db.Sys.Exec(context.Background(), `UPDATE webhooks SET segredo_anterior_ate = now() - interval '1 minute' WHERE id = $1`, w.ID)
	x.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)
	reqs = rec.pedidos()
	p = reqs[len(reqs)-1]
	if strings.Count(p.H.Get("Nitrous-Signature"), "v1=") != 1 || webhooks.Conferir(p.H.Get("Nitrous-Signature"), p.Corpo, novo, time.Now()) != nil ||
		webhooks.Conferir(p.H.Get("Nitrous-Signature"), p.Corpo, w.Segredo, time.Now()) == nil {
		t.Fatalf("depois de 24 h só o segredo novo vale: %s", p.H.Get("Nitrous-Signature"))
	}

	// limite de testes por webhook
	var ultimo resp
	for range 12 {
		ultimo = x.c.do("POST", "/v1/webhooks/"+w.ID+"/teste", nil)
		if ultimo.Status == 429 {
			break
		}
	}
	if ultimo.Status != 429 {
		t.Fatalf("deveria limitar os testes seguidos: %d", ultimo.Status)
	}
}

// Nenhum campo de custo sai no corpo do webhook (a empresa toda lê o canal; custo é restrito por S-08).
func TestWebhooksSemCusto(t *testing.T) {
	h := setup(t)
	x := novoCenarioWH(t, h, "Webhooks Sem Custo", 3)
	rec := novoReceptor(t)
	x.criar(t, rec.URL, "estoque.*")
	txEmpresa(t, h, x.tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		return eventos.Publicar(ctx, tx, eventos.EstoqueAjustado, uuid.New(), map[string]any{"id": "1", "numero": 7, "custo_medio": "12,00",
			"itens": []map[string]any{{"item_id": "a", "quantidade": "2", "custo_unit": "3,00", "margem_pct": "10"}}})
	})
	rodadas(t, h, 1)
	reqs := rec.pedidos()
	if len(reqs) != 1 {
		t.Fatalf("chamadas: %d", len(reqs))
	}
	s := strings.ToLower(string(reqs[0].Corpo))
	if strings.Contains(s, "custo") || strings.Contains(s, "margem") || !strings.Contains(s, `"quantidade":"2"`) {
		t.Fatalf("corpo: %s", reqs[0].Corpo)
	}
}

// Isolamento: RLS nas duas tabelas, FK composta, API de uma empresa não vê a outra, evento de uma não vai ao webhook de outra,
// e o histórico sai junto com o evento no expurgo.
func TestIsolamentoWebhooks(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a := novoCenarioWH(t, h, "Webhooks Iso A", 3)
	b := novoCenarioWH(t, h, "Webhooks Iso B", 3)
	recA, recB := novoReceptor(t), novoReceptor(t)
	wA := a.criar(t, recA.URL, "*")
	wB := b.criar(t, recB.URL, "*")

	// B não enxerga nem mexe no webhook da A
	var lista []map[string]any
	b.c.do("GET", "/v1/webhooks", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["id"] != wB.ID {
		t.Fatalf("a B viu webhook da A: %v", lista)
	}
	expect(t, b.c.do("GET", "/v1/webhooks/"+wA.ID, nil), 404)
	expect(t, b.c.do("PUT", "/v1/webhooks/"+wA.ID, map[string]any{"nome": "x", "url": recB.URL, "eventos": []string{"*"}}), 404)
	expect(t, b.c.do("DELETE", "/v1/webhooks/"+wA.ID, nil), 404)
	expect(t, b.c.do("POST", "/v1/webhooks/"+wA.ID+"/pausar", nil), 404)
	expect(t, b.c.do("POST", "/v1/webhooks/"+wA.ID+"/segredo", nil), 404)
	expect(t, b.c.do("POST", "/v1/webhooks/"+wA.ID+"/teste", nil), 404)
	expect(t, b.c.do("GET", "/v1/webhooks/"+wA.ID+"/entregas", nil), 404)
	expect(t, b.c.do("POST", "/v1/webhooks/"+wA.ID+"/reenviar-canceladas", nil), 404)
	// loja da outra empresa
	expect(t, b.c.do("POST", "/v1/webhooks", map[string]any{"nome": "x", "url": recB.URL, "loja_id": a.loja, "eventos": []string{"*"}}), 422)

	// um evento da A só chega ao webhook da A
	aggA := uuid.New()
	a.publicar(t, h, eventos.VendaCriada, aggA)
	rodadas(t, h, 1)
	if len(recA.pedidos()) != 1 || len(recB.pedidos()) != 0 {
		t.Fatalf("A=%d B=%d", len(recA.pedidos()), len(recB.pedidos()))
	}
	entA := a.entregas(t, wA.ID, "")[0]["id"].(string)
	expect(t, b.c.do("GET", "/v1/webhooks/"+wB.ID+"/entregas/"+entA, nil), 404)
	expect(t, b.c.do("POST", "/v1/webhooks/"+wB.ID+"/entregas/"+entA+"/reenviar", nil), 404)

	// RLS e FK composta
	for _, tabela := range []string{"webhooks", "webhook_entregas"} {
		txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO webhooks (id, tenant_id, nome, url, loja_id, eventos, segredo_cifrado) VALUES ($1, $2, 'x', 'https://x.test', $3, '{*}', '\x00')`, uuid.New(), b.tenant, a.loja); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a loja de outra empresa: %v", err)
	}
	eid := eventoIDDe(t, h, aggA, eventos.VendaCriada)
	aggB := uuid.New()
	b.publicar(t, h, eventos.VendaCriada, aggB)
	eidB := eventoIDDe(t, h, aggB, eventos.VendaCriada)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_id, evento_tipo) VALUES ($1, $2, $3, $4, 'venda.criada')`, uuid.New(), b.tenant, wA.ID, eidB); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar o webhook de outra empresa: %v", err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO webhook_entregas (id, tenant_id, webhook_id, evento_id, evento_tipo) VALUES ($1, $2, $3, $4, 'venda.criada')`, uuid.New(), b.tenant, wB.ID, eid); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar o evento de outra empresa: %v", err)
	}
	txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO webhooks (id, tenant_id, nome, url, eventos, segredo_cifrado) VALUES ($1, $2, 'x', 'https://x.test', '{*}', '\x00')`, uuid.New(), a.tenant); err == nil {
			t.Fatal("B gravou webhook em nome da A")
		}
		return nil
	})

	// o histórico acompanha o evento: o expurgo apaga as entregas junto; o cadastro fica
	if contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE webhook_id = $1`, wA.ID) != 1 {
		t.Fatal("deveria haver uma entrega da A")
	}
	if _, err := h.app.Eventos.Expurgar(ctx, time.Now().Add(time.Hour), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE webhook_id = $1`, wA.ID) != 0 || contar(t, h, `SELECT count(*) FROM webhooks WHERE id = $1`, wA.ID) != 1 {
		t.Fatal("o expurgo deveria apagar o histórico e manter o webhook")
	}
	// apagar o webhook leva o histórico
	b.publicar(t, h, eventos.VendaCriada, uuid.New())
	rodadas(t, h, 1)
	expect(t, b.c.do("DELETE", "/v1/webhooks/"+wB.ID, nil), 204)
	if contar(t, h, `SELECT count(*) FROM webhook_entregas WHERE webhook_id = $1`, wB.ID) != 0 {
		t.Fatal("o histórico deveria sair com o webhook")
	}
}
