package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"nitrous/api/internal/ai"
)

// IA-V2-02: pela rota de verdade, com as ferramentas de verdade do MCP, o prefixo não muda entre perguntas de telas diferentes,
// o razão guarda a leitura e a escrita do cache e /ia/uso informa a taxa de acerto. Nada chama a rede real.
func TestIAV202CachePromptPelaRota(t *testing.T) {
	var mu sync.Mutex
	var corpos []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		corpos = append(corpos, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":50,"output_tokens":10,"cache_read_input_tokens":30,"cache_creation_input_tokens":40}}`))
	}))
	t.Cleanup(srv.Close)
	h, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, "Loja IA Cache")

	var antes map[string]any
	c.do("GET", "/v1/ia/uso", nil).JSON(&antes)
	if _, tem := antes["cache_acerto_pct"]; tem {
		t.Fatalf("sem chamada hoje não há taxa de acerto: %v", antes)
	}
	perguntar := func(rota, titulo string) {
		expect(t, c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "quanto vendi?", "contexto": map[string]any{"rota": rota, "titulo": titulo}}), 200)
	}
	perguntar("/vendas", "Vendas de 01/12/2026")
	perguntar("/financeiro", "Contas a pagar de 19/12/2026")

	type corpo struct {
		Tools    json.RawMessage `json:"tools"`
		System   json.RawMessage `json:"system"`
		Messages json.RawMessage `json:"messages"`
	}
	var um, dois corpo
	mu.Lock()
	defer mu.Unlock()
	if len(corpos) != 2 {
		t.Fatalf("chamadas: %d", len(corpos))
	}
	if err := json.Unmarshal([]byte(corpos[0]), &um); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(corpos[1]), &dois); err != nil {
		t.Fatal(err)
	}
	if string(um.Tools) != string(dois.Tools) || string(um.System) != string(dois.System) {
		t.Fatalf("o prefixo mudou entre as perguntas:\n%s\n%s", um.System, dois.System)
	}
	var ferramentas []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(um.Tools, &ferramentas); err != nil {
		t.Fatal(err)
	}
	nomes := make([]string, len(ferramentas))
	for i, f := range ferramentas {
		nomes[i] = f.Name
	}
	if len(nomes) < 10 || !slices.IsSorted(nomes) {
		t.Fatalf("ferramentas fora de ordem: %v", nomes)
	}
	if !strings.Contains(string(um.System), `"cache_control"`) || strings.Contains(string(um.System), "/vendas") || strings.Contains(string(um.Tools), "cache_control") {
		t.Fatalf("system: %s", um.System)
	}
	// a tela vai na pergunta, depois do ponto de cache
	msgs := string(um.Messages)
	if i, j := strings.Index(msgs, `"cache_control"`), strings.Index(msgs, "Vendas de 01/12/2026"); i < 0 || j < i {
		t.Fatalf("a tela deveria vir depois do ponto de cache: %s", msgs)
	}

	// razão: entrada 120 (50 comuns + 30 lidos + 40 gravados); 50×2 + 30×0,10 + 40×2,50 + 10×10 = 303 micro-dólares por chamada
	var entrada, cache, custo, n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), sum(tokens_entrada), sum(tokens_cache), sum(custo_microusd) FROM ia_gastos WHERE origem = 'assistente' AND estado = 'liquidado'`).Scan(&n, &entrada, &cache, &custo); err != nil {
		t.Fatal(err)
	}
	if n != 2 || entrada != 240 || cache != 60 || custo != 606 {
		t.Fatalf("razão: n=%d entrada=%d cache=%d custo=%d", n, entrada, cache, custo)
	}
	var uso map[string]any
	c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
	if uso["cache_acerto_pct"] != float64(25) || uso["gasto_microusd"] != float64(606) {
		t.Fatalf("uso: %v", uso)
	}
	// outra empresa não vê os tokens desta
	outra, _ := h.empresa("Loja IA Cache Vizinha")
	var alheio map[string]any
	outra.do("GET", "/v1/ia/uso", nil).JSON(&alheio)
	if _, tem := alheio["cache_acerto_pct"]; tem {
		t.Fatalf("a taxa de acerto vazou de empresa: %v", alheio)
	}
}
