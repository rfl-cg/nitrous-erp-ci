package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// IA-V2-01: Anthropic usa defer_loading + tool_search_tool_bm25_20251119 + cabeçalho beta advanced-tool-use-2025-11-20,
// e preserva server_tool_use e tool_search_tool_result entre rodadas (Chat e ChatStream).
func TestIAV201AnthropicDeferLoading(t *testing.T) {
	t.Run("monta buscador nativo, defer_loading e cabecalho beta", func(t *testing.T) {
		var mu sync.Mutex
		var beta string
		var corpo []byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			beta = r.Header.Get("anthropic-beta")
			corpo = b
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(respAnthropic))
		}))
		t.Cleanup(srv.Close)
		p := &Anthropic{APIKey: "k", Model: ModeloAnthropicChat, BaseURL: srv.URL}
		req := Request{
			System: "Instruções fixas.",
			Cache:  true,
			Tools: []Tool{
				{Name: "listar_notas_fiscais", Description: "Notas fiscais", Schema: json.RawMessage(`{"type":"object"}`), DeferLoading: true},
				{Name: "buscar_clientes", Description: "Clientes", Schema: json.RawMessage(`{"type":"object"}`), DeferLoading: false},
			},
			Messages: []Message{{Role: User, Content: "oi"}},
		}
		if _, err := p.Chat(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		if beta != "advanced-tool-use-2025-11-20" {
			t.Fatalf("anthropic-beta: %q", beta)
		}
		var parsed struct {
			Tools []map[string]any `json:"tools"`
		}
		if err := json.Unmarshal(corpo, &parsed); err != nil {
			t.Fatal(err)
		}
		if len(parsed.Tools) != 3 {
			t.Fatalf("esperava buscador + 2 ferramentas, vieram %d: %s", len(parsed.Tools), corpo)
		}
		if parsed.Tools[0]["type"] != "tool_search_tool_bm25_20251119" || parsed.Tools[0]["name"] != "tool_search_tool_bm25" {
			t.Fatalf("buscador nativo ausente na primeira posição: %v", parsed.Tools[0])
		}
		if parsed.Tools[1]["name"] != "buscar_clientes" || parsed.Tools[1]["defer_loading"] != nil {
			t.Fatalf("ferramenta núcleo não deveria ter defer_loading: %v", parsed.Tools[1])
		}
		if parsed.Tools[2]["name"] != "listar_notas_fiscais" || parsed.Tools[2]["defer_loading"] != true {
			t.Fatalf("ferramenta adiada deveria ter defer_loading=true: %v", parsed.Tools[2])
		}
	})

	t.Run("combina cabeçalho beta de compactação e defer_loading", func(t *testing.T) {
		p := &Anthropic{APIKey: "k", Model: ModeloAnthropicChat}
		h := p.cabecalhos(Request{
			Messages: []Message{{Role: Assistant, Compactacao: json.RawMessage(`{"type":"compaction","content":"r","signature":"s"}`)}},
			Tools:    []Tool{{Name: "x", DeferLoading: true}},
		})
		if h["anthropic-beta"] != "compact-2026-09-04,advanced-tool-use-2025-11-20" {
			t.Fatalf("anthropic-beta combinado: %q", h["anthropic-beta"])
		}
	})

	t.Run("preserva server_tool_use e tool_search_tool_result entre rodadas no Chat", func(t *testing.T) {
		var reqs [][]byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			reqs = append(reqs, b)
			w.Header().Set("Content-Type", "application/json")
			if len(reqs) == 1 {
				_, _ = w.Write([]byte(`{"model":"claude-sonnet-5-5","content":[` +
					`{"type":"server_tool_use","id":"srvtoolu_1","name":"tool_search_tool_bm25","input":{"query":"nota fiscal"}},` +
					`{"type":"tool_search_tool_result","tool_use_id":"srvtoolu_1","content":{"type":"tool_search_tool_search_result","tool_references":[{"type":"tool_reference","tool_name":"ver_nf"}]}},` +
					`{"type":"tool_use","id":"tu1","name":"ver_nf","input":{"numero":42}}` +
					`],"usage":{"input_tokens":50,"output_tokens":20}}`))
				return
			}
			_, _ = w.Write([]byte(`{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"A nota 42 está autorizada."}],"usage":{"input_tokens":70,"output_tokens":10}}`))
		}))
		t.Cleanup(srv.Close)
		p := &Anthropic{APIKey: "k", Model: ModeloAnthropicChat, BaseURL: srv.URL}
		nf := ToolDef{
			Tool:     Tool{Name: "ver_nf", Description: "Consulta nota fiscal", Schema: json.RawMessage(`{"type":"object"}`), DeferLoading: true},
			ReadOnly: true,
			Run: func(context.Context, json.RawMessage) (any, error) {
				return map[string]any{"numero": 42, "status": "autorizada"}, nil
			},
		}
		res, err := RunVerified(context.Background(), p, Request{System: "fixo", Cache: true, Messages: []Message{{Role: User, Content: "como está a nota 42?"}}}, []ToolDef{nf}, 4, nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != "A nota 42 está autorizada." || len(reqs) != 2 {
			t.Fatalf("resultado: %+v (reqs=%d)", res, len(reqs))
		}
		segunda := string(reqs[1])
		for _, trecho := range []string{`"server_tool_use"`, `"srvtoolu_1"`, `"tool_search_tool_result"`, `"tool_reference"`} {
			if !strings.Contains(segunda, trecho) {
				t.Fatalf("faltou %s na 2ª chamada: %s", trecho, segunda)
			}
		}
	})

	t.Run("preserva server_tool_use e tool_search_tool_result no ChatStream", func(t *testing.T) {
		var reqs [][]byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			reqs = append(reqs, b)
			w.Header().Set("Content-Type", "text/event-stream")
			if len(reqs) == 1 {
				_, _ = io.WriteString(w, strings.Join([]string{
					`event: message_start`,
					`data: {"type":"message_start","message":{"model":"claude-sonnet-5-5","usage":{"input_tokens":50,"output_tokens":0}}}`,
					``,
					`event: content_block_start`,
					`data: {"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_9","name":"tool_search_tool_bm25","input":{}}}`,
					``,
					`event: content_block_delta`,
					`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"nf\"}"}}`,
					``,
					`event: content_block_start`,
					`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_search_tool_result","tool_use_id":"srvtoolu_9","content":{"type":"tool_search_tool_search_result","tool_references":[{"type":"tool_reference","tool_name":"ver_nf"}]}}}`,
					``,
					`event: content_block_start`,
					`data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"tu9","name":"ver_nf","input":{}}}`,
					``,
					`event: content_block_delta`,
					`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"numero\":7}"}}`,
					``,
					`event: message_delta`,
					`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}`,
					``,
				}, "\n"))
				return
			}
			_, _ = io.WriteString(w, strings.Join([]string{
				`event: message_start`,
				`data: {"type":"message_start","message":{"model":"claude-sonnet-5-5","usage":{"input_tokens":60,"output_tokens":0}}}`,
				``,
				`event: content_block_start`,
				`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				``,
				`event: content_block_delta`,
				`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Nota 7 ok."}}`,
				``,
				`event: message_delta`,
				`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
				``,
			}, "\n"))
		}))
		t.Cleanup(srv.Close)
		p := &Anthropic{APIKey: "k", Model: ModeloAnthropicChat, BaseURL: srv.URL}
		nf := ToolDef{
			Tool:     Tool{Name: "ver_nf", Description: "Consulta NF", Schema: json.RawMessage(`{"type":"object"}`), DeferLoading: true},
			ReadOnly: true,
			Run:      func(context.Context, json.RawMessage) (any, error) { return map[string]any{"numero": 7}, nil },
		}
		var deltas strings.Builder
		res, err := RunVerifiedObs(context.Background(), p, Request{System: "fixo", Cache: true, Messages: []Message{{Role: User, Content: "nota 7?"}}}, []ToolDef{nf}, 4, nil, &Observador{Texto: func(d string) { deltas.WriteString(d) }})
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != "Nota 7 ok." || deltas.String() != "Nota 7 ok." || len(reqs) != 2 {
			t.Fatalf("stream: %+v deltas=%q reqs=%d", res, deltas.String(), len(reqs))
		}
		segunda := string(reqs[1])
		for _, trecho := range []string{`"server_tool_use"`, `"srvtoolu_9"`, `"query":"nf"`, `"tool_search_tool_result"`} {
			if !strings.Contains(segunda, trecho) {
				t.Fatalf("faltou %s na 2ª chamada stream: %s", trecho, segunda)
			}
		}
	})
}

// IA-V2-01: ResultadoDescoberta ativa ferramentas novas no meio do laço (DeepSeek / OpenAI) sem consumir o limite de 3 leituras.
func TestIAV201DescobertaDinamicaNoLaco(t *testing.T) {
	var reqs []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		reqs = append(reqs, body)
		w.Header().Set("Content-Type", "application/json")
		switch len(reqs) {
		case 1:
			// 1ª rodada: chama a busca para descobrir a ferramenta fora do núcleo
			_, _ = w.Write([]byte(`{"model":"deepseek-chat","choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"buscar_ferramentas","arguments":"{\"consulta\":\"boleto\"}"}}]}}],"usage":{"prompt_tokens":100,"completion_tokens":10}}`))
		case 2:
			// 2ª rodada: chama a ferramenta recém-ativada (e 2 outras leituras para provar que a busca não gastou cota de 3 leituras)
			_, _ = w.Write([]byte(`{"model":"deepseek-chat","choices":[{"message":{"content":"","tool_calls":[{"id":"c2","type":"function","function":{"name":"listar_boletos","arguments":"{}"}},{"id":"c3","type":"function","function":{"name":"ler_a","arguments":"{}"}},{"id":"c4","type":"function","function":{"name":"ler_b","arguments":"{}"}}]}}],"usage":{"prompt_tokens":150,"completion_tokens":15}}`))
		default:
			_, _ = w.Write([]byte(`{"model":"deepseek-chat","choices":[{"message":{"content":"Há 4 boletos no valor de R$ 980,00."}}],"usage":{"prompt_tokens":180,"completion_tokens":12}}`))
		}
	}))
	t.Cleanup(srv.Close)

	boleto := ToolDef{
		Tool:     Tool{Name: "listar_boletos", Description: "Lista boletos", Schema: json.RawMessage(`{"type":"object"}`)},
		ReadOnly: true,
		Run: func(context.Context, json.RawMessage) (any, error) {
			return map[string]any{"total": 4, "valor": "980.00"}, nil
		},
	}
	lerA := ToolDef{Tool: Tool{Name: "ler_a", Description: "A", Schema: json.RawMessage(`{"type":"object"}`)}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) { return map[string]any{"a": 1}, nil }}
	lerB := ToolDef{Tool: Tool{Name: "ler_b", Description: "B", Schema: json.RawMessage(`{"type":"object"}`)}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) { return map[string]any{"b": 2}, nil }}
	busca := ToolDef{
		Tool:     Tool{Name: "buscar_ferramentas", Description: "Busca", Schema: json.RawMessage(`{"type":"object"}`)},
		ReadOnly: false,
		Run: func(context.Context, json.RawMessage) (any, error) {
			return ResultadoDescoberta{Saida: map[string]any{"encontradas": []string{"listar_boletos"}}, Ferramentas: []ToolDef{boleto}}, nil
		},
	}

	p := &OpenAICompat{ID: ProvedorDeepSeek, APIKey: "k", Model: "deepseek-chat", BaseURL: srv.URL}
	res, err := RunVerified(context.Background(), p, Request{System: "fixo", Messages: []Message{{Role: User, Content: "quantos boletos?"}}}, []ToolDef{lerA, lerB, busca}, 6, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Há 4 boletos no valor de R$ 980,00." {
		t.Fatalf("resposta inesperada: %q", res.Text)
	}
	if len(reqs) != 3 {
		t.Fatalf("esperava 3 rodadas, houve %d", len(reqs))
	}
	b1, _ := json.Marshal(reqs[0]["tools"])
	b2, _ := json.Marshal(reqs[1]["tools"])
	if strings.Contains(string(b1), "listar_boletos") {
		t.Fatalf("listar_boletos não deveria ir na 1ª rodada: %s", b1)
	}
	if !strings.Contains(string(b2), "listar_boletos") {
		t.Fatalf("listar_boletos deveria entrar na 2ª rodada após a descoberta: %s", b2)
	}
	// nenhuma das 3 leituras de negócio foi barrada pelo limite de 3 leituras
	m2, _ := json.Marshal(reqs[2]["messages"])
	if strings.Contains(string(m2), "limite de 3 leituras") {
		t.Fatalf("a busca consumiu cota das 3 leituras de negócio: %s", m2)
	}
}
