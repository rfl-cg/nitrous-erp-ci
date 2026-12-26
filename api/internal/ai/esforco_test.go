package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// servidorGravando devolve as respostas na ordem (a última se repete) e guarda o corpo de cada pedido.
func servidorGravando(t *testing.T, respostas ...string) (*httptest.Server, *[]string) {
	t.Helper()
	var corpos []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		corpos = append(corpos, string(b))
		resp := respostas[min(len(corpos), len(respostas))-1]
		if strings.HasPrefix(resp, "data:") || strings.HasPrefix(resp, "event:") {
			w.Header().Set("Content-Type", "text/event-stream")
		}
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return srv, &corpos
}

const (
	antesDeepSeek  = `{"max_tokens":2048,"messages":[{"content":"S","role":"system"},{"content":"oi","role":"user"}],"model":"MODELO"}`
	antesAnthropic = `{"max_tokens":2048,"messages":[{"content":[{"text":"oi","type":"text"}],"role":"user"}],"model":"MODELO","system":"S"}`
)

func pedidoOi(e Esforco) Request {
	return Request{System: "S", Messages: []Message{{Role: User, Content: "oi"}}, MaxTokens: 2048, Esforco: e}
}

// IA-ESFORCO-62: o corpo exato por nível, provedor e modelo. «Padrão» (ou vazio) é byte a byte o pedido de antes.
func TestEsforcoCorpoPorNivel(t *testing.T) {
	campo := func(base, depois, campos string) string {
		return strings.Replace(base, depois, campos+depois, 1)
	}
	comDS := func(v string) string {
		return strings.TrimSuffix(antesDeepSeek, "}") + `,"reasoning_effort":"` + v + `"}`
	}
	saida := func(efeito string) string {
		return campo(antesAnthropic, `"system":"S"`, `"output_config":{"effort":"`+efeito+`"},`)
	}
	rapidoAnt := func(tipo string) string {
		return strings.TrimSuffix(saida("low"), "}") + `,"thinking":{"type":"` + tipo + `"}}`
	}
	casos := []struct {
		provedor, modelo string
		nivel            Esforco
		quer             string
	}{
		{ProvedorDeepSeek, "deepseek-flash", "", antesDeepSeek},
		{ProvedorDeepSeek, "deepseek-flash", EsforcoPadrao, antesDeepSeek},
		{ProvedorDeepSeek, "deepseek-flash", EsforcoRapido, comDS("none")},
		{ProvedorDeepSeek, "deepseek-flash", EsforcoBaixo, comDS("low")},
		{ProvedorDeepSeek, "deepseek-v4-flash", EsforcoAlto, comDS("high")},
		{ProvedorDeepSeek, "deepseek-v4-pro", EsforcoMaximo, comDS("max")},
		{ProvedorDeepSeek, "deepseek-chat", EsforcoMaximo, antesDeepSeek}, // nome antigo: nada é enviado
		{"openai", "gpt-5-mini", EsforcoAlto, antesDeepSeek},              // outros compatíveis seguem como antes
		{"opencode", "deepseek-flash", EsforcoAlto, antesDeepSeek},
		{ProvedorAnthropic, "claude-sonnet-5-5", "", antesAnthropic},
		{ProvedorAnthropic, "claude-sonnet-5-5", EsforcoPadrao, antesAnthropic},
		{ProvedorAnthropic, "claude-sonnet-5-5", EsforcoRapido, rapidoAnt("between_tools")},
		{ProvedorAnthropic, "claude-haiku-5-5", EsforcoRapido, rapidoAnt("disabled")},
		{ProvedorAnthropic, "claude-sonnet-5-5-20261201", EsforcoBaixo, saida("low")},
		{ProvedorAnthropic, "claude-sonnet-5-5", EsforcoAlto, saida("high")},
		{ProvedorAnthropic, "claude-haiku-5-5", EsforcoMaximo, saida("max")},
		{ProvedorAnthropic, "claude-opus-5-6", EsforcoMaximo, antesAnthropic},
	}
	for _, c := range casos {
		var resposta string
		if c.provedor == ProvedorAnthropic {
			resposta = `{"content":[{"type":"text","text":"ok"}]}`
		} else {
			resposta = `{"choices":[{"message":{"content":"ok"}}]}`
		}
		srv, corpos := servidorGravando(t, resposta)
		var p Provider = &OpenAICompat{ID: c.provedor, APIKey: "k", Model: c.modelo, BaseURL: srv.URL}
		if c.provedor == ProvedorAnthropic {
			p = &Anthropic{APIKey: "k", Model: c.modelo, BaseURL: srv.URL}
		}
		if _, err := p.Chat(context.Background(), pedidoOi(c.nivel)); err != nil {
			t.Fatal(err)
		}
		if quer := strings.Replace(c.quer, "MODELO", c.modelo, 1); (*corpos)[0] != quer {
			t.Errorf("%s %s %q:\n got %s\nquer %s", c.provedor, c.modelo, c.nivel, (*corpos)[0], quer)
		}
	}
}

func TestEsforcoEfetivoEAceito(t *testing.T) {
	for _, e := range Esforcos {
		if !AceitaEsforco(ProvedorDeepSeek, "deepseek-flash", e) {
			t.Errorf("deepseek-flash deveria aceitar %q", e)
		}
		if AceitaEsforco(ProvedorDeepSeek, "deepseek-chat", e) != (e == EsforcoPadrao) {
			t.Errorf("deepseek-chat só aceita o padrão: %q", e)
		}
	}
	if AceitaEsforco(ProvedorDeepSeek, "deepseek-flash", "medio") || EsforcoEfetivo(ProvedorDeepSeek, "deepseek-flash", "medio") != "" {
		t.Error("nível desconhecido não vale")
	}
	if EsforcoEfetivo(ProvedorDeepSeek, "deepseek-flash", EsforcoPadrao) != "" || EsforcoEfetivo(ProvedorDeepSeek, "deepseek-chat", EsforcoAlto) != "" {
		t.Error("padrão e modelo sem suporte não mandam nada")
	}
	if EsforcoRapido.Pensa() || EsforcoPadrao.Pensa() || !EsforcoBaixo.Pensa() {
		t.Error("Pensa")
	}
}

const (
	dsPedeFerramenta = `{"model":"deepseek-flash","choices":[{"finish_reason":"tool_calls","message":{"content":"","reasoning_content":"RACIOCINIO-SECRETO","tool_calls":[{"id":"c1","type":"function","function":{"name":"listar","arguments":"{}"}}]}}],"usage":{"prompt_tokens":10,"completion_tokens":30}}`
	dsResposta       = `{"model":"deepseek-flash","choices":[{"finish_reason":"stop","message":{"content":"Tudo certo.","reasoning_content":"OUTRO-RACIOCINIO"}}],"usage":{"prompt_tokens":10,"completion_tokens":30}}`
)

var ferramentaListar = []ToolDef{{Tool: Tool{Name: "listar", Schema: json.RawMessage(`{"type":"object"}`)}, ReadOnly: true,
	Run: func(context.Context, json.RawMessage) (any, error) { return map[string]any{"ok": true}, nil }}}

// Com esforço escolhido o reasoning_content volta na rodada seguinte e nunca aparece na resposta; no «Padrão» o pedido segue como antes.
func TestEsforcoRaciocinioNoLacoDeFerramentas(t *testing.T) {
	for _, c := range []struct {
		nivel Esforco
		volta bool
	}{{"", false}, {EsforcoPadrao, false}, {EsforcoAlto, true}, {EsforcoRapido, false}} {
		srv, corpos := servidorGravando(t, dsPedeFerramenta, dsResposta)
		p := &OpenAICompat{ID: ProvedorDeepSeek, APIKey: "k", Model: "deepseek-flash", BaseURL: srv.URL}
		req := pedidoOi(c.nivel)
		r, err := Run(context.Background(), p, req, ferramentaListar, 3)
		if err != nil || r.Text != "Tudo certo." {
			t.Fatalf("%q: %v %+v", c.nivel, err, r)
		}
		if len(*corpos) != 2 {
			t.Fatalf("%q: %d pedidos", c.nivel, len(*corpos))
		}
		voltou := strings.Contains((*corpos)[1], `"reasoning_content":"RACIOCINIO-SECRETO"`)
		if voltou != c.volta {
			t.Errorf("%q: reasoning_content de volta = %v: %s", c.nivel, voltou, (*corpos)[1])
		}
		if out, _ := json.Marshal(r); strings.Contains(string(out), "RACIOCINIO") {
			t.Errorf("%q: o raciocínio vazou na resposta: %s", c.nivel, out)
		}
	}
}

// As respostas antigas (do histórico, sem raciocínio guardado) vão com reasoning_content vazio quando o modelo vai pensar.
func TestEsforcoHistoricoNoModoDeRaciocinio(t *testing.T) {
	req := pedidoOi(EsforcoAlto)
	req.Messages = []Message{{Role: User, Content: "a"}, {Role: Assistant, Content: "b"}, {Role: User, Content: "c"}}
	p := &OpenAICompat{ID: ProvedorDeepSeek, Model: "deepseek-flash"}
	for e, quer := range map[Esforco]bool{EsforcoAlto: true, EsforcoRapido: false, "": false} {
		req.Esforco = e
		b, _ := json.Marshal(p.montar(req))
		if got := strings.Contains(string(b), `"content":"b","reasoning_content":""`); got != quer {
			t.Errorf("%q: %s", e, b)
		}
	}
}

// O nome antigo do padrão do código só troca de modelo quando a empresa escolhe um nível.
func TestEsforcoModeloAntigo(t *testing.T) {
	for _, c := range []struct {
		provedor, modelo string
		e                Esforco
		quer             string
		ok               bool
	}{
		{ProvedorDeepSeek, "deepseek-chat", EsforcoPadrao, "deepseek-chat", true},
		{ProvedorDeepSeek, "deepseek-chat", "", "deepseek-chat", true},
		{ProvedorDeepSeek, "deepseek-chat", EsforcoAlto, "deepseek-flash", true},
		{ProvedorDeepSeek, "deepseek-chat", EsforcoRapido, "deepseek-flash", true},
		{ProvedorDeepSeek, "deepseek-chat", "medio", "deepseek-chat", false},
		{ProvedorDeepSeek, "deepseek-v4-pro", EsforcoMaximo, "deepseek-v4-pro", true},
		{ProvedorDeepSeek, "deepseek-reasoner", EsforcoAlto, "deepseek-reasoner", false},
		{"openai", "deepseek-chat", EsforcoAlto, "deepseek-chat", false},
	} {
		if m, ok := ModeloParaEsforco(c.provedor, c.modelo, c.e); m != c.quer || ok != c.ok {
			t.Errorf("%s %s %q: %s %v", c.provedor, c.modelo, c.e, m, ok)
		}
	}
}

func TestEsforcoFluxoNaoExpoeORaciocinio(t *testing.T) {
	sse := `data: {"model":"deepseek-flash","choices":[{"delta":{"reasoning_content":"RACIOCINIO-"}}]}` + "\n\n" +
		`data: {"choices":[{"delta":{"reasoning_content":"SECRETO"}}]}` + "\n\n" +
		`data: {"choices":[{"delta":{"content":"Pronto."},"finish_reason":"stop"}]}` + "\n\n" +
		`data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":40}}` + "\n\n" + "data: [DONE]\n\n"
	for _, nivel := range []Esforco{EsforcoMaximo, ""} {
		srv, corpos := servidorGravando(t, sse)
		p := &OpenAICompat{ID: ProvedorDeepSeek, APIKey: "k", Model: "deepseek-flash", BaseURL: srv.URL}
		texto := ""
		r, err := p.ChatStream(context.Background(), pedidoOi(nivel), func(d string) { texto += d })
		if err != nil || r.Text != "Pronto." || texto != "Pronto." || r.Usage.OutputTokens != 40 {
			t.Fatalf("%q: %v %+v texto=%q", nivel, err, r, texto)
		}
		quer := strings.Replace(strings.Replace(antesDeepSeek, "MODELO", "deepseek-flash", 1), `"model":"deepseek-flash"`, `"model":"deepseek-flash","stream":true,"stream_options":{"include_usage":true}`, 1)
		if nivel == "" && ((*corpos)[0] != quer || r.Bruto != nil) {
			t.Errorf("fluxo no padrão mudou: %s bruto=%s", (*corpos)[0], r.Bruto)
		}
	}
}

// O limite gasto só pensando é um erro próprio, com o uso junto (a chamada foi cobrada); no «Padrão» nada muda.
func TestEsforcoLimiteGastoPensando(t *testing.T) {
	vazio := `{"model":"deepseek-flash","choices":[{"finish_reason":"length","message":{"content":"","reasoning_content":"x"}}],"usage":{"prompt_tokens":10,"completion_tokens":4096}}`
	srv, _ := servidorGravando(t, vazio)
	p := &OpenAICompat{ID: ProvedorDeepSeek, APIKey: "k", Model: "deepseek-flash", BaseURL: srv.URL}
	r, err := p.Chat(context.Background(), pedidoOi(EsforcoBaixo))
	if !errors.Is(err, ErrSemEspaco) || r.Usage.OutputTokens != 4096 {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err = p.Chat(context.Background(), pedidoOi("")); err != nil {
		t.Fatalf("no padrão a resposta vazia segue como antes: %v", err)
	}
	fluxo := `data: {"choices":[{"delta":{"reasoning_content":"x"},"finish_reason":"length"}]}` + "\n\n" + `data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4096}}` + "\n\ndata: [DONE]\n\n"
	srv, _ = servidorGravando(t, fluxo)
	p.BaseURL = srv.URL
	if r, err = p.ChatStream(context.Background(), pedidoOi(EsforcoAlto), nil); !errors.Is(err, ErrSemEspaco) || r.Usage.OutputTokens != 4096 {
		t.Fatalf("fluxo: %v %+v", err, r)
	}

	srv, _ = servidorGravando(t, `{"model":"claude-sonnet-5-5","stop_reason":"max_tokens","content":[],"usage":{"input_tokens":5,"output_tokens":8192}}`)
	a := &Anthropic{APIKey: "k", Model: ModeloAnthropicChat, BaseURL: srv.URL}
	if r, err = a.Chat(context.Background(), pedidoOi(EsforcoAlto)); !errors.Is(err, ErrSemEspaco) || r.Usage.OutputTokens != 8192 {
		t.Fatalf("anthropic: %v %+v", err, r)
	}
	if _, err = a.Chat(context.Background(), pedidoOi("")); !errors.Is(err, ErrSemResposta) {
		t.Fatalf("anthropic no padrão: %v", err)
	}
}
