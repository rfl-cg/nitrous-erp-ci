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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("anthropic-beta") != "compact-2026-09-04" {
			t.Error("sem cabeçalho de compactação")
		}
		var body struct{ Compaction struct{ Type string } }
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Compaction.Type != "summarize" {
			t.Errorf("pedido inválido: %v", err)
		}
		fmt.Fprintf(w, `{"stop_reason":"compaction","content":[%s],"usage":{"iterations":[{"type":"compaction","input_tokens":144,"output_tokens":27}]}}`, bloco)
	}))
	defer srv.Close()
	p := &Anthropic{BaseURL: srv.URL, Model: ModeloAnthropicChat}
	r, err := p.Chat(t.Context(), Request{Compactar: true, Messages: []Message{{Role: User, Content: "Prefiro boleto"}}})
	if err != nil || r.Text != "Prefere boleto" || string(r.Bruto) != bloco || r.Usage.InputTokens != 144 || r.Usage.OutputTokens != 27 {
		t.Fatalf("compactação: %+v %v", r, err)
	}
	continua := Request{Messages: []Message{{Role: Assistant, Compactacao: r.Bruto}, {Role: User, Content: "Qual forma?"}}, Cache: true}
	b, err := json.Marshal(p.montar(continua))
	if err != nil || !strings.Contains(string(b), bloco) || p.cabecalhos(continua)["anthropic-beta"] == "" {
		t.Fatalf("bloco não voltou intacto: %s", b)
	}
}
