package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// pedidoCapturado guarda o caminho, os cabeçalhos e o corpo cru recebidos pelo provedor falso.
type pedidoCapturado struct {
	Caminho string
	Headers http.Header
	Corpo   []byte
}

// capturarBruto sobe um provedor falso que guarda caminho, cabeçalhos e corpo cru e responde com o status dado.
func capturarBruto(t *testing.T, status int, resposta string) (string, *pedidoCapturado) {
	t.Helper()
	var cap pedidoCapturado
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cap.Caminho = r.URL.Path
		cap.Headers = r.Header.Clone()
		cap.Corpo, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		if status > 0 {
			w.WriteHeader(status)
		}
		_, _ = w.Write([]byte(resposta))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &cap
}

// corpoCru sobe um provedor falso que guarda o corpo exato de cada pedido.
func corpoCru(t *testing.T, resposta string) (string, *[]byte) {
	t.Helper()
	url, cap := capturarBruto(t, http.StatusOK, resposta)
	return url, &cap.Corpo
}

const (
	respAnthropic = `{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`
	respDeepSeek  = `{"model":"deepseek-chat","choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`
)

// pedidoIAV202 é uma conversa com histórico, ferramentas fora da ordem alfabética e a tela como parte volátil.
func pedidoIAV202(tela string, ferramentas ...Tool) Request {
	if len(ferramentas) == 0 {
		ferramentas = []Tool{ferramentaIAV202("listar_vendas"), ferramentaIAV202("buscar_clientes")}
	}
	return Request{System: "Instruções fixas.", Contexto: "\n\nA pessoa está na tela: " + tela, Cache: true, MaxTokens: 2048, Tools: ferramentas, Messages: []Message{
		{Role: User, Content: "oi"}, {Role: Assistant, Content: "olá"}, {Role: User, Content: "quanto vendi?"},
	}}
}

func ferramentaIAV202(nome string) Tool {
	return Tool{Name: nome, Description: "d", Schema: json.RawMessage(`{"type":"object"}`)}
}

func enviarAnthropic(t *testing.T, req Request) []byte {
	t.Helper()
	url, corpo := corpoCru(t, respAnthropic)
	if _, err := (&Anthropic{APIKey: "k", Model: ModeloAnthropicChat, BaseURL: url}).Chat(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	return *corpo
}

// prefixo devolve os bytes de ferramentas + system, o que o cache reaproveita entre perguntas.
func prefixo(t *testing.T, corpo []byte) string {
	t.Helper()
	var b struct {
		Tools  json.RawMessage `json:"tools"`
		System json.RawMessage `json:"system"`
	}
	if err := json.Unmarshal(corpo, &b); err != nil {
		t.Fatal(err)
	}
	return string(b.Tools) + string(b.System)
}

func TestIAPrefixoEstavel(t *testing.T) {
	um := enviarAnthropic(t, pedidoIAV202("Vendas de 01/12/2026 /vendas"))
	// Outra tela, outra data e as ferramentas registradas em outra ordem: o prefixo não muda um byte.
	dois := enviarAnthropic(t, pedidoIAV202("Contas a pagar de 19/12/2026 /financeiro", ferramentaIAV202("buscar_clientes"), ferramentaIAV202("listar_vendas")))
	if prefixo(t, um) != prefixo(t, dois) {
		t.Fatalf("prefixo mudou:\n%s\n%s", prefixo(t, um), prefixo(t, dois))
	}
	for _, volatil := range []string{"tela", "01/12/2026"} {
		if strings.Contains(prefixo(t, um), volatil) {
			t.Fatalf("o prefixo carrega parte volátil (%q): %s", volatil, prefixo(t, um))
		}
	}
}

func TestIAAnthropicCacheControl(t *testing.T) {
	const marca = `"cache_control":{"type":"ephemeral"}`
	t.Run("pontos de cache no system e na pergunta, com a tela depois", func(t *testing.T) {
		got := string(enviarAnthropic(t, pedidoIAV202("/vendas")))
		want := `{"max_tokens":2048,"messages":[` +
			`{"content":[{"text":"oi","type":"text"}],"role":"user"},` +
			`{"content":[{"text":"olá","type":"text"}],"role":"assistant"},` +
			`{"content":[{` + marca + `,"text":"quanto vendi?","type":"text"},{"text":"A pessoa está na tela: /vendas","type":"text"}],"role":"user"}],` +
			`"model":"claude-sonnet-5-5",` +
			`"system":[{` + marca + `,"text":"Instruções fixas.","type":"text"}],` +
			`"tools":[{"description":"d","input_schema":{"type":"object"},"name":"buscar_clientes"},{"description":"d","input_schema":{"type":"object"},"name":"listar_vendas"}]}`
		if got != want {
			t.Fatalf("corpo da Anthropic:\n%s\nquero:\n%s", got, want)
		}
	})

	t.Run("na rodada de ferramenta o histórico não muda e o ponto anda para o resultado", func(t *testing.T) {
		req := pedidoIAV202("/vendas")
		primeira := string(enviarAnthropic(t, req))
		req.Messages = append(req.Messages,
			Message{Role: Assistant, ToolCalls: []ToolCall{{ID: "c1", Name: "listar_vendas", Args: json.RawMessage(`{}`)}}},
			Message{Role: ToolRole, ToolCallID: "c1", Content: "[]"},
			Message{Role: Assistant, Content: "nada"},
			Message{Role: User, Content: "Números não conferidos"})
		segunda := string(enviarAnthropic(t, req))
		// Tirando as marcas, o que já foi mandado continua igual, com a tela na pergunta atual (a Anthropic recusa histórico reescrito).
		mensagens := func(s string) string {
			s = strings.ReplaceAll(s, marca+",", "")
			return s[strings.Index(s, `"messages":[`):strings.Index(s, `],"model"`)]
		}
		if !strings.HasPrefix(mensagens(segunda), mensagens(primeira)+",") {
			t.Fatalf("o histórico mudou entre as rodadas:\n%s\n%s", mensagens(primeira), mensagens(segunda))
		}
		if n := strings.Count(segunda, marca); n != 2 || !strings.Contains(segunda, `{`+marca+`,"text":"Números não conferidos","type":"text"}`) {
			t.Fatalf("pontos de cache (%d): %s", n, segunda)
		}
	})

	t.Run("sem Cache a Anthropic recebe o corpo de antes", func(t *testing.T) {
		req := pedidoIAV202("/vendas")
		req.Cache = false
		got := string(enviarAnthropic(t, req))
		if strings.Contains(got, "cache_control") || !strings.Contains(got, `"system":"Instruções fixas.\n\nA pessoa está na tela: /vendas"`) || !strings.Contains(got, `"tools":[{"description":"d","input_schema":{"type":"object"},"name":"listar_vendas"}`) {
			t.Fatalf("sem cache: %s", got)
		}
	})

	t.Run("deepseek recebe o mesmo corpo de antes, byte a byte", func(t *testing.T) {
		url, corpo := corpoCru(t, respDeepSeek)
		p := &OpenAICompat{ID: "deepseek", APIKey: "k", Model: "deepseek-chat", BaseURL: url}
		req := pedidoIAV202("/vendas")
		req.Messages = append(req.Messages,
			Message{Role: Assistant, ToolCalls: []ToolCall{{ID: "c1", Name: "listar_vendas", Args: json.RawMessage(`{}`)}}},
			Message{Role: ToolRole, ToolCallID: "c1", Content: "[]"})
		if _, err := p.Chat(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		golden := `{"max_tokens":2048,"messages":[` +
			`{"content":"Instruções fixas.\n\nA pessoa está na tela: /vendas","role":"system"},` +
			`{"content":"oi","role":"user"},{"content":"olá","role":"assistant"},{"content":"quanto vendi?","role":"user"},` +
			`{"content":"","role":"assistant","tool_calls":[{"function":{"arguments":"{}","name":"listar_vendas"},"id":"c1","type":"function"}]},` +
			`{"content":"[]","role":"tool","tool_call_id":"c1"}],` +
			`"model":"deepseek-chat",` +
			`"tools":[{"function":{"description":"d","name":"listar_vendas","parameters":{"type":"object"}},"type":"function"},{"function":{"description":"d","name":"buscar_clientes","parameters":{"type":"object"}},"type":"function"}]}`
		if string(*corpo) != golden {
			t.Fatalf("corpo da DeepSeek mudou:\n%s\nquero:\n%s", *corpo, golden)
		}
	})
}

// A escrita no cache aparece separada no uso (entra na entrada e é cobrada à parte).
func TestIAV202UsoComEscritaNoCache(t *testing.T) {
	url, _ := corpoCru(t, `{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":2,"cache_read_input_tokens":300,"cache_creation_input_tokens":40}}`)
	r, err := Run(context.Background(), &Anthropic{APIKey: "k", Model: ModeloAnthropicChat, BaseURL: url}, pedidoIAV202("/x"), nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Usage != (Usage{InputTokens: 350, OutputTokens: 2, CachedTokens: 300, CacheWriteTokens: 40}) {
		t.Fatalf("uso: %+v", r.Usage)
	}
}
