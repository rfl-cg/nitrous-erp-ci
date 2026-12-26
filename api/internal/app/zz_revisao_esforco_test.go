package app_test

// Sondas do revisor do ia-esforco-62 (descartáveis: nunca vão para o branch do pacote). Cada uma só registra o que acontece.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/ai"
)

type provedorSonda struct {
	mu        sync.Mutex
	corpos    []map[string]any
	responder func(w http.ResponseWriter, r *http.Request, n int, corpo map[string]any)
}

func (p *provedorSonda) sobe(t *testing.T, nome string) (*harness, *client) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var corpo map[string]any
		_ = json.Unmarshal(b, &corpo)
		p.mu.Lock()
		p.corpos = append(p.corpos, corpo)
		n := len(p.corpos)
		p.mu.Unlock()
		p.responder(w, r, n, corpo)
	}))
	t.Cleanup(srv.Close)
	return subirComIA(t, ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekBaseURL: srv.URL + "/v1"}, nome)
}

func sseSonda(w http.ResponseWriter, linhas ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, l := range linhas {
		_, _ = fmt.Fprint(w, l+"\n\n")
	}
	w.(http.Flusher).Flush()
}

func razaoSonda(t *testing.T, h *harness, empresa string) string {
	t.Helper()
	var s string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT COALESCE(string_agg(g.estado || ':' || g.modelo || ':in=' || COALESCE(g.tokens_entrada, -1) || ':out=' || COALESCE(g.tokens_saida, -1) || ':custo=' || g.custo_microusd, ' | ' ORDER BY g.created_at), '(vazio)')
		FROM ia_gastos g JOIN tenants t ON t.id = g.tenant_id WHERE t.nome = $1`, empresa).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func histSonda(t *testing.T, h *harness, empresa string) string {
	t.Helper()
	var s string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT COALESCE(string_agg(m.papel || '=' || left(m.conteudo, 40), ' | ' ORDER BY m.created_at), '(vazio)')
		FROM ia_mensagens m JOIN tenants t ON t.id = m.tenant_id WHERE t.nome = $1`, empresa).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func poeSonda(t *testing.T, c *client, nivel string) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco(nivel)), 200)
}

const pensandoSSE = `data: {"model":"deepseek-flash","choices":[{"delta":{"reasoning_content":"RACIOCINIO-RACIOCINIO-RACIOCINIO-RACIOCINIO-RACIOCINIO-RACIOCINIO-"}}]}`

// «Parar» enquanto pensa: o provedor é cancelado? o que o razão cobra? como fica a conversa na pergunta seguinte?
func TestSondaRevisaoParar(t *testing.T) {
	cancelado := make(chan struct{}, 1)
	chegou := make(chan struct{}, 1)
	p := &provedorSonda{}
	p.responder = func(w http.ResponseWriter, r *http.Request, n int, _ map[string]any) {
		if n == 1 {
			sseSonda(w, pensandoSSE)
			chegou <- struct{}{}
			<-r.Context().Done()
			cancelado <- struct{}{}
			return
		}
		sseSonda(w, `data: {"model":"deepseek-flash","choices":[{"delta":{"content":"Pronto."},"finish_reason":"stop"}]}`, `data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5}}`, `data: [DONE]`)
	}
	h, c := p.sobe(t, "Sonda Parar")
	poeSonda(t, c, "alto")
	st, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": "primeira pergunta parada"})
	if st != 200 {
		t.Fatalf("status %d", st)
	}
	ini, _ := prox()
	var d struct {
		ConversaID string `json:"conversa_id"`
	}
	_ = json.Unmarshal(ini.Dados, &d)
	<-chegou
	t0 := time.Now()
	for e := range pulsoOuNada(prox) {
		t.Logf("evento: %s", e)
		break
	}
	fechar()
	select {
	case <-cancelado:
		t.Logf("provedor cancelado depois de %v", time.Since(t0))
	case <-time.After(10 * time.Second):
		t.Errorf("SONDA: o provedor NÃO foi cancelado")
	}
	time.Sleep(time.Second)
	t.Logf("SONDA razão depois de parar: %s", razaoSonda(t, h, "Sonda Parar"))
	t.Logf("SONDA histórico depois de parar: %s", histSonda(t, h, "Sonda Parar"))
	_, prox, fechar = abrirStream(t, c, map[string]any{"mensagem": "segunda pergunta", "conversa_id": d.ConversaID})
	defer fechar()
	for e, ok := prox(); ok && e.Nome != "fim" && e.Nome != "erro"; e, ok = prox() {
	}
	p.mu.Lock()
	b, _ := json.Marshal(p.corpos[len(p.corpos)-1]["messages"])
	p.mu.Unlock()
	msgs := string(b)
	if i := strings.Index(msgs, "primeira pergunta"); i >= 0 {
		t.Logf("SONDA mensagens da 2ª pergunta (a partir da 1ª): %s", msgs[max(0, i-40):])
	}
}

// pulsoOuNada evita travar esperando um evento que não vem enquanto o modelo pensa.
func pulsoOuNada(prox func() (eventoSSE, bool)) <-chan string {
	ch := make(chan string, 1)
	go func() {
		if e, ok := prox(); ok {
			ch <- e.Nome
		}
		close(ch)
	}()
	go func() { time.Sleep(2 * time.Second); defer func() { _ = recover() }(); ch <- "(nada em 2 s)" }()
	return ch
}

// Conexão do provedor cai no meio do raciocínio (ele cobra): o que fica no razão?
func TestSondaRevisaoQueda(t *testing.T) {
	p := &provedorSonda{}
	p.responder = func(w http.ResponseWriter, _ *http.Request, _ int, _ map[string]any) {
		sseSonda(w, pensandoSSE)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}
	h, c := p.sobe(t, "Sonda Queda")
	poeSonda(t, c, "maximo")
	_, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": "cai no meio"})
	defer fechar()
	for e, ok := prox(); ok; e, ok = prox() {
		t.Logf("SONDA queda evento %s %s", e.Nome, e.Dados)
		if e.Nome == "fim" || e.Nome == "erro" {
			break
		}
	}
	t.Logf("SONDA queda razão: %s", razaoSonda(t, h, "Sonda Queda"))
}

// O dia em que o nome antigo parar de responder: o que a pessoa vê no «Padrão», e a reserva volta?
func TestSondaRevisaoModeloMorto(t *testing.T) {
	p := &provedorSonda{}
	p.responder = func(w http.ResponseWriter, _ *http.Request, _ int, corpo map[string]any) {
		if corpo["model"] == "deepseek-chat" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"Model Not Exist","type":"invalid_request_error"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(respPensada("Atendido pelo flash.")))
	}
	h, c := p.sobe(t, "Sonda Morto")
	r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
	t.Logf("SONDA padrão com nome morto: %d %s", r.Status, r.Body)
	t.Logf("SONDA razão: %s", razaoSonda(t, h, "Sonda Morto"))
	poeSonda(t, c, "rapido")
	r = c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
	t.Logf("SONDA rápido com nome morto: %d %s", r.Status, r.Body)
}

// «Parar» depois de o modelo já ter proposto uma ação (segunda rodada pensando): a proposta fica no banco sem cartão?
func TestSondaRevisaoPropostaEscondida(t *testing.T) {
	cancelado := make(chan struct{}, 1)
	p := &provedorSonda{}
	p.responder = func(w http.ResponseWriter, r *http.Request, n int, _ map[string]any) {
		if n == 1 {
			sseSonda(w, pensandoSSE,
				`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"propor_criar_cliente","arguments":"{\"nome\":\"Cliente Sonda\",\"tipo_pessoa\":\"PF\"}"}}]},"finish_reason":"tool_calls"}]}`,
				`data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":50}}`, `data: [DONE]`)
			return
		}
		sseSonda(w, pensandoSSE)
		<-r.Context().Done()
		cancelado <- struct{}{}
	}
	h, c := p.sobe(t, "Sonda Proposta")
	poeSonda(t, c, "alto")
	_, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": "cadastre o cliente Cliente Sonda"})
	for e, ok := prox(); ok; e, ok = prox() {
		t.Logf("SONDA proposta evento %s %s", e.Nome, e.Dados)
		if e.Nome == "ferramenta" {
			break
		}
	}
	time.Sleep(time.Second)
	fechar()
	select {
	case <-cancelado:
	case <-time.After(10 * time.Second):
		t.Errorf("SONDA: o provedor NÃO foi cancelado na 2ª rodada")
	}
	time.Sleep(time.Second)
	var estados string
	_ = h.db.Sys.QueryRow(context.Background(), `SELECT COALESCE(string_agg(a.estado, ','), '(nenhuma)') FROM ia_acoes a JOIN tenants t ON t.id = a.tenant_id WHERE t.nome = 'Sonda Proposta'`).Scan(&estados)
	t.Logf("SONDA ações no banco depois de parar: %s", estados)
	t.Logf("SONDA razão: %s", razaoSonda(t, h, "Sonda Proposta"))
	t.Logf("SONDA histórico: %s", histSonda(t, h, "Sonda Proposta"))
}
