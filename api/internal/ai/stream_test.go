package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func servidorSSE(t *testing.T, eventos ...string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range eventos {
			fmt.Fprint(w, e+"\n\n")
			w.(http.Flusher).Flush()
		}
	}))
}

// IA-V2-05: o formato OpenAI (DeepSeek) em fluxo junta o texto, as chamadas de ferramenta e o uso do último pedaço.
func TestIAV205StreamOpenAI(t *testing.T) {
	srv := servidorSSE(t,
		`data: {"model":"m","choices":[{"delta":{"content":"Olá "}}]}`,
		`data: {"choices":[{"delta":{"content":"mundo"}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"buscar_clientes","arguments":"{\"b"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"usca\":\"x\"}"}}]}}]}`,
		`data: {"choices":[],"usage":{"prompt_tokens":50,"completion_tokens":7,"prompt_cache_hit_tokens":10}}`,
		`data: [DONE]`)
	defer srv.Close()
	p := &OpenAICompat{ID: "deepseek", APIKey: "k", Model: "m", BaseURL: srv.URL}
	var pedacos []string
	r, err := p.ChatStream(context.Background(), Request{Messages: []Message{{Role: User, Content: "oi"}}}, func(s string) { pedacos = append(pedacos, s) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pedacos, "|") != "Olá |mundo" || r.Text != "Olá mundo" {
		t.Errorf("texto: %v %q", pedacos, r.Text)
	}
	if len(r.ToolCalls) != 1 || r.ToolCalls[0].Name != "buscar_clientes" || string(r.ToolCalls[0].Args) != `{"busca":"x"}` {
		t.Errorf("ferramentas: %+v", r.ToolCalls)
	}
	if r.Usage.InputTokens != 50 || r.Usage.OutputTokens != 7 || r.Usage.CachedTokens != 10 {
		t.Errorf("uso: %+v", r.Usage)
	}
}

// O formato da Anthropic: blocos de texto, raciocínio (volta intacto) e ferramenta, com o uso no início e no fim.
func TestIAV205StreamAnthropic(t *testing.T) {
	srv := servidorSSE(t,
		"event: message_start\ndata: "+`{"type":"message_start","message":{"model":"claude-sonnet-5-5","usage":{"input_tokens":5,"output_tokens":1,"cache_read_input_tokens":20,"cache_creation_input_tokens":3}}}`,
		"event: content_block_start\ndata: "+`{"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hum"}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
		"event: content_block_start\ndata: "+`{"type":"content_block_start","index":1,"content_block":{"type":"text"}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Vou "}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"ver."}}`,
		"event: content_block_start\ndata: "+`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"t1","name":"buscar_clientes"}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"busca\":"}}`,
		"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"x\"}"}}`,
		"event: message_delta\ndata: "+`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}`,
		"event: message_stop\ndata: "+`{"type":"message_stop"}`)
	defer srv.Close()
	p := &Anthropic{APIKey: "k", Model: "claude-sonnet-5-5", BaseURL: srv.URL}
	var visto strings.Builder
	r, err := p.ChatStream(context.Background(), Request{Messages: []Message{{Role: User, Content: "oi"}}}, func(s string) { visto.WriteString(s) })
	if err != nil {
		t.Fatal(err)
	}
	if visto.String() != "Vou ver." || r.Text != "Vou ver." {
		t.Errorf("texto: %q %q", visto.String(), r.Text)
	}
	if len(r.ToolCalls) != 1 || string(r.ToolCalls[0].Args) != `{"busca":"x"}` || r.ToolCalls[0].ID != "t1" {
		t.Errorf("ferramentas: %+v", r.ToolCalls)
	}
	if r.Usage.InputTokens != 28 || r.Usage.OutputTokens != 42 || r.Usage.CachedTokens != 20 || r.Usage.CacheWriteTokens != 3 {
		t.Errorf("uso: %+v", r.Usage)
	}
	if !strings.Contains(string(r.Bruto), `"signature":"sig"`) || !strings.Contains(string(r.Bruto), `"thinking":"hum"`) {
		t.Errorf("raciocínio perdido: %s", r.Bruto)
	}
}

// O laço avisa o observador: texto em tempo real, ferramenta, e «limpar» quando a rodada pediu ferramentas.
func TestIAV205LacoObservador(t *testing.T) {
	var eventos []string
	obs := &Observador{
		Texto:      func(s string) { eventos = append(eventos, "t:"+s) },
		Ferramenta: func(n string) { eventos = append(eventos, "f:"+n) },
		Limpar:     func() { eventos = append(eventos, "limpar") },
	}
	r, err := RunVerifiedObs(context.Background(), Fake{}, Request{Messages: []Message{{Role: User, Content: "texto longo"}}}, nil, 3, nil, obs)
	if err != nil {
		t.Fatal(err)
	}
	if r.Text != TextoLongoFake || len(eventos) != 60 || eventos[0] != "t:palavraaa " {
		t.Errorf("texto %q eventos %d %v", r.Text, len(eventos), eventos[:2])
	}
}

func TestIAV203CompactacaoAnthropic(t *testing.T) {
	const bloco = `{"type":"compaction","content":"Prefere boleto","signature":"assinatura-teste"}`
	respCompacta := fmt.Sprintf(`{"model":"claude-sonnet-5-5","stop_reason":"compaction","content":[%s],"usage":{"iterations":[{"type":"compaction","input_tokens":144,"output_tokens":27,"cache_read_input_tokens":10,"cache_creation_input_tokens":5}]}}`, bloco)

	t.Run("cabeçalho beta, formato do corpo e leitura do uso das iterações", func(t *testing.T) {
		url, cap := capturarBruto(t, http.StatusOK, respCompacta)
		p := &Anthropic{APIKey: "k-compacta", BaseURL: url, Model: ModeloAnthropicChat}
		r, err := p.Chat(t.Context(), Request{
			System:    "Resuma a conversa.",
			MaxTokens: 600,
			Compactar: true,
			Messages:  []Message{{Role: User, Content: "Prefiro boleto"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if cap.Caminho != "/v1/messages" {
			t.Fatalf("caminho: %q", cap.Caminho)
		}
		if cap.Headers.Get("x-api-key") != "k-compacta" || cap.Headers.Get("anthropic-version") != "2023-06-01" || cap.Headers.Get("anthropic-beta") != "compact-2026-09-04" {
			t.Fatalf("cabeçalhos: %+v", cap.Headers)
		}
		var corpo struct {
			Model      string `json:"model"`
			MaxTokens  int    `json:"max_tokens"`
			System     string `json:"system"`
			Compaction struct {
				Type string `json:"type"`
			} `json:"compaction"`
			Messages []struct {
				Role    string `json:"role"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(cap.Corpo, &corpo); err != nil {
			t.Fatal(err)
		}
		if corpo.Model != ModeloAnthropicChat || corpo.MaxTokens != 600 || corpo.System != "Resuma a conversa." || corpo.Compaction.Type != "summarize" {
			t.Fatalf("corpo inválido: %s", cap.Corpo)
		}
		if len(corpo.Messages) != 1 || corpo.Messages[0].Role != "user" || len(corpo.Messages[0].Content) != 1 || corpo.Messages[0].Content[0].Text != "Prefiro boleto" {
			t.Fatalf("mensagens inválidas: %s", cap.Corpo)
		}
		if r.Text != "Prefere boleto" || string(r.Bruto) != bloco {
			t.Fatalf("resposta da compactação: text=%q bruto=%s", r.Text, r.Bruto)
		}
		if r.Usage != (Usage{InputTokens: 159, OutputTokens: 27, CachedTokens: 10, CacheWriteTokens: 5}) {
			t.Fatalf("uso: %+v", r.Usage)
		}
	})

	t.Run("bloco assinado volta intacto pela rede com cabeçalho beta e sem campo compaction", func(t *testing.T) {
		url, cap := capturarBruto(t, http.StatusOK, respAnthropic)
		p := &Anthropic{APIKey: "k-compacta", BaseURL: url, Model: ModeloAnthropicChat}
		continua := Request{
			System:   "Instruções fixas.",
			Cache:    true,
			Messages: []Message{{Role: Assistant, Compactacao: json.RawMessage(bloco)}, {Role: User, Content: "Qual forma?"}},
		}
		if _, err := p.Chat(t.Context(), continua); err != nil {
			t.Fatal(err)
		}
		if cap.Headers.Get("anthropic-beta") != "compact-2026-09-04" {
			t.Fatalf("cabeçalho beta ausente ao reenviar bloco: %+v", cap.Headers)
		}
		var raw map[string]any
		if err := json.Unmarshal(cap.Corpo, &raw); err != nil {
			t.Fatal(err)
		}
		if _, tem := raw["compaction"]; tem {
			t.Fatalf("chamada comum com bloco não deve pedir compaction: %s", cap.Corpo)
		}
		if !strings.Contains(string(cap.Corpo), bloco) {
			t.Fatalf("bloco não voltou intacto: %s", cap.Corpo)
		}
	})

	t.Run("resumo próprio sem compactação não envia cabeçalho beta nem campo compaction", func(t *testing.T) {
		url, cap := capturarBruto(t, http.StatusOK, respAnthropic)
		p := &Anthropic{APIKey: "k-compacta", BaseURL: url, Model: ModeloAnthropicChat}
		if _, err := p.Chat(t.Context(), Request{System: "Resuma.", MaxTokens: 600, Messages: []Message{{Role: User, Content: "oi"}}}); err != nil {
			t.Fatal(err)
		}
		if cap.Headers.Get("anthropic-beta") != "" {
			t.Fatalf("não deveria enviar anthropic-beta: %q", cap.Headers.Get("anthropic-beta"))
		}
		if strings.Contains(string(cap.Corpo), `"compaction"`) {
			t.Fatalf("não deveria enviar campo compaction: %s", cap.Corpo)
		}
	})

	for _, tc := range []struct {
		nome   string
		status int
		corpo  string
	}{
		{nome: "recusa 4xx devolve erro com status", status: http.StatusBadRequest, corpo: `{"type":"error","error":{"type":"invalid_request_error","message":"compaction beta not enabled"}}`},
		{nome: "recusa 5xx devolve erro com status", status: http.StatusServiceUnavailable, corpo: `{"type":"error","error":{"type":"overloaded_error","message":"temporarily unavailable"}}`},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			url, cap := capturarBruto(t, tc.status, tc.corpo)
			p := &Anthropic{APIKey: "k-compacta", BaseURL: url, Model: ModeloAnthropicChat}
			_, err := p.Chat(t.Context(), Request{Compactar: true, MaxTokens: 600, Messages: []Message{{Role: User, Content: "Prefiro boleto"}}})
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("respondeu %d", tc.status)) {
				t.Fatalf("esperava erro %d, veio: %v", tc.status, err)
			}
			if cap.Headers.Get("anthropic-beta") != "compact-2026-09-04" {
				t.Fatalf("cabeçalho beta ausente antes da recusa: %+v", cap.Headers)
			}
		})
	}
}
