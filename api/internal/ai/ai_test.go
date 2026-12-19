package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fake simula um provedor: na 1ª chamada pede a ferramenta "somar"; na 2ª responde com o resultado.
func fake(t *testing.T, formato string) (*httptest.Server, *[]map[string]any) {
	var reqs []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		reqs = append(reqs, body)
		primeira := len(reqs) == 1
		w.Header().Set("Content-Type", "application/json")
		switch formato {
		case "anthropic":
			if r.Header.Get("x-api-key") != "k" || r.URL.Path != "/v1/messages" {
				t.Errorf("anthropic: cabeçalho/caminho errado %s", r.URL.Path)
			}
			if primeira {
				w.Write([]byte(`{"model":"claude-x","content":[{"type":"text","text":"vou somar"},{"type":"tool_use","id":"tu1","name":"somar","input":{"a":2,"b":3}}],"usage":{"input_tokens":10,"output_tokens":5}}`))
				return
			}
			w.Write([]byte(`{"model":"claude-x","content":[{"type":"text","text":"O resultado é 5."}],"usage":{"input_tokens":20,"output_tokens":6}}`))
		default:
			if r.Header.Get("Authorization") != "Bearer k" || r.URL.Path != "/v1/chat/completions" {
				t.Errorf("openai: cabeçalho/caminho errado %s", r.URL.Path)
			}
			if primeira {
				w.Write([]byte(`{"model":"gpt-x","choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"somar","arguments":"{\"a\":2,\"b\":3}"}}]}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
				return
			}
			w.Write([]byte(`{"model":"gpt-x","choices":[{"message":{"content":"O resultado é 5."}}],"usage":{"prompt_tokens":20,"completion_tokens":6}}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs
}

var somar = ToolDef{
	Tool:     Tool{Name: "somar", Description: "soma dois números", Schema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"number"},"b":{"type":"number"}}}`)},
	ReadOnly: true,
	Run: func(_ context.Context, args json.RawMessage) (any, error) {
		var in struct{ A, B float64 }
		_ = json.Unmarshal(args, &in)
		return map[string]float64{"resultado": in.A + in.B}, nil
	},
}

func TestProvedoresComFerramentas(t *testing.T) {
	for _, formato := range []string{"anthropic", "openai", "deepseek", "opencode"} {
		t.Run(formato, func(t *testing.T) {
			srvFmt := "openai"
			if formato == "anthropic" {
				srvFmt = "anthropic"
			}
			srv, reqs := fake(t, srvFmt)
			cfg := Config{Default: formato}
			switch formato {
			case "anthropic":
				cfg.AnthropicKey, cfg.AnthropicBaseURL = "k", srv.URL
			case "openai":
				cfg.OpenAIKey, cfg.OpenAIBaseURL = "k", srv.URL+"/v1"
			case "deepseek":
				cfg.DeepSeekKey, cfg.DeepSeekBaseURL = "k", srv.URL+"/v1"
			case "opencode":
				cfg.OpenCodeKey, cfg.OpenCodeBaseURL, cfg.OpenCodeModel = "k", srv.URL+"/v1", "modelo-go"
			}
			reg := FromConfig(cfg)
			p, err := reg.Get("")
			if err != nil || p.Name() != formato {
				t.Fatalf("provedor: %v %v", p, err)
			}
			r, err := Run(context.Background(), p, Request{System: "seja breve", Messages: []Message{{Role: User, Content: "quanto é 2+3?"}}}, []ToolDef{somar}, 4)
			if err != nil {
				t.Fatal(err)
			}
			if r.Text != "O resultado é 5." || len(r.ToolsUsed) != 1 || r.ToolsUsed[0] != "somar" || r.Steps != 2 || r.Usage.InputTokens != 30 {
				t.Fatalf("resultado: %+v", r)
			}
			// a 2ª chamada precisa levar o resultado da ferramenta de volta ao modelo
			b, _ := json.Marshal((*reqs)[1])
			if !strings.Contains(string(b), `resultado`) || !strings.Contains(string(b), `5`) {
				t.Fatalf("resultado da ferramenta não foi enviado: %s", b)
			}
			if formato == "anthropic" && !strings.Contains(string(b), `"tool_result"`) {
				t.Fatalf("formato anthropic: %s", b)
			}
			if formato != "anthropic" && !strings.Contains(string(b), `"role":"tool"`) {
				t.Fatalf("formato openai: %s", b)
			}
		})
	}
}

func TestCatalogoSemChaves(t *testing.T) {
	reg := FromConfig(Config{})
	if _, err := reg.Get(""); err == nil {
		t.Fatal("sem chaves não deveria haver provedor")
	}
	cat := reg.Catalogo()
	if len(cat) != 4 || cat[0].Configurado {
		t.Fatalf("catálogo: %+v", cat)
	}
	// OpenCode Go exige URL (não há endereço padrão confirmado)
	reg = FromConfig(Config{OpenCodeKey: "k"})
	if _, err := reg.Get("opencode"); err == nil {
		t.Fatal("opencode sem URL não deveria ser registrado")
	}
}

// capturar sobe um servidor que guarda o corpo recebido e responde com a resposta dada.
func capturar(t *testing.T, resposta string) (*httptest.Server, *map[string]any) {
	var corpo map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &corpo)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(resposta))
	}))
	t.Cleanup(srv.Close)
	return srv, &corpo
}

func TestAnthropicMontaImagemEPDF(t *testing.T) {
	srv, corpo := capturar(t, `{"model":"c","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}`)
	p := &Anthropic{APIKey: "k", Model: "m", BaseURL: srv.URL}
	_, err := p.Chat(context.Background(), Request{MaxTokens: 100, Messages: []Message{{Role: User, Content: "leia", Anexos: []Anexo{
		{MediaType: "image/png", Data: []byte("img")}, {MediaType: "application/pdf", Data: []byte("pdf")}}}}})
	if err != nil {
		t.Fatal(err)
	}
	msgs := (*corpo)["messages"].([]any)
	blocos := msgs[0].(map[string]any)["content"].([]any)
	if len(blocos) != 3 {
		t.Fatalf("blocos: %v", blocos)
	}
	img, doc, txt := blocos[0].(map[string]any), blocos[1].(map[string]any), blocos[2].(map[string]any)
	src := img["source"].(map[string]any)
	if img["type"] != "image" || src["type"] != "base64" || src["media_type"] != "image/png" || src["data"] != base64.StdEncoding.EncodeToString([]byte("img")) {
		t.Fatalf("imagem: %v", img)
	}
	if doc["type"] != "document" || doc["source"].(map[string]any)["media_type"] != "application/pdf" {
		t.Fatalf("pdf: %v", doc)
	}
	if txt["type"] != "text" || txt["text"] != "leia" {
		t.Fatalf("texto: %v", txt)
	}
}

func TestOpenAICompatMontaImagemEIgnoraPDF(t *testing.T) {
	srv, corpo := capturar(t, `{"model":"g","choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	anexos := []Anexo{{MediaType: "image/jpeg", Data: []byte("img")}, {MediaType: "application/pdf", Data: []byte("pdf")}}
	p := &OpenAICompat{ID: "openai", APIKey: "k", Model: "m", BaseURL: srv.URL, Imagens: true}
	if _, err := p.Chat(context.Background(), Request{Messages: []Message{{Role: User, Content: "leia", Anexos: anexos}}}); err != nil {
		t.Fatal(err)
	}
	partes := (*corpo)["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if len(partes) != 2 { // a imagem e o texto; o PDF nunca vai
		t.Fatalf("partes: %v", partes)
	}
	url := partes[0].(map[string]any)["image_url"].(map[string]any)["url"]
	if url != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString([]byte("img")) {
		t.Fatalf("url: %v", url)
	}
	if partes[1].(map[string]any)["text"] != "leia" {
		t.Fatalf("texto: %v", partes[1])
	}
	if p.LePDF() || !p.LeImagem() {
		t.Fatal("OpenAICompat não lê PDF e lê imagem")
	}

	// sem visão, o anexo não é enviado: a mensagem vai como texto puro
	sem := &OpenAICompat{ID: "deepseek", APIKey: "k", Model: "m", BaseURL: srv.URL}
	if _, err := sem.Chat(context.Background(), Request{Messages: []Message{{Role: User, Content: "leia", Anexos: anexos}}}); err != nil {
		t.Fatal(err)
	}
	if c := (*corpo)["messages"].([]any)[0].(map[string]any)["content"]; c != "leia" {
		t.Fatalf("sem visão deveria ser texto puro: %v", c)
	}
}

func TestFakeResumoDiarioDevolveJSON(t *testing.T) {
	r, err := Fake{}.Chat(context.Background(), Request{System: "Você redige o resumo diário de um ERP para comércio", Messages: []Message{{Role: User, Content: `<dados>{"data":"30/11/2026","itens":[{"tipo":"pagar","titulo":"Contas a pagar"}]}</dados>`}}})
	if err != nil || !strings.Contains(r.Text, `"ordem":["pagar"]`) || !strings.Contains(r.Text, "contas a pagar") {
		t.Fatalf("%v %s", err, r.Text)
	}
}

// IA-V2-11: o provedor do Assistente vem do ambiente; vazio é a DeepSeek; só tem efeito se houver chave dele.
func TestIAV211SelecaoPorAmbiente(t *testing.T) {
	for _, c := range []struct {
		valor string
		nome  string
		ok    bool
	}{{"", ProvedorDeepSeek, true}, {" DeepSeek ", ProvedorDeepSeek, true}, {"anthropic", ProvedorAnthropic, true}, {"ANTHROPIC", ProvedorAnthropic, true}, {"openai", ProvedorDeepSeek, false}} {
		if n, ok := ProvedorIADe(c.valor); n != c.nome || ok != c.ok {
			t.Fatalf("ProvedorIADe(%q) = %q, %v", c.valor, n, ok)
		}
	}
	both := Config{AnthropicKey: "a", DeepSeekKey: "d"}
	if p, ok := FromConfig(both).IA(); !ok || p.Name() != "deepseek" {
		t.Fatalf("padrão: %v %v", p, ok)
	}
	both.Provedor = "anthropic"
	reg := FromConfig(both)
	if p, ok := reg.IA(); !ok || p.Name() != "anthropic" || p.DefaultModel() != ModeloAnthropicChat {
		t.Fatalf("anthropic: %v %v", p, ok)
	}
	if reg.ChaveIA() != "a chave da Anthropic" || FromConfig(Config{}).ChaveIA() != "a chave da DeepSeek" {
		t.Fatalf("mensagens: %q", reg.ChaveIA())
	}
	// sem a chave do escolhido não há provedor, nem que o outro tenha chave
	if _, ok := FromConfig(Config{Provedor: "anthropic", DeepSeekKey: "d"}).IA(); ok {
		t.Fatal("anthropic sem chave não pode cair na DeepSeek")
	}
	if _, ok := FromConfig(Config{AnthropicKey: "a"}).IA(); ok {
		t.Fatal("deepseek sem chave não pode cair na Anthropic")
	}
	var nulo *Registry
	if _, ok := nulo.IA(); ok || nulo.NomeIA() != "deepseek" {
		t.Fatal("registro nulo")
	}
}

// O provedor falso responde pelos dois nomes, para o E2E e os testes exercitarem as duas escolhas sem rede.
func TestIAV211FakeNosDoisFormatos(t *testing.T) {
	d := FromConfig(Config{Fake: true})
	pd, ok := d.IA()
	if !ok || pd.Name() != "deepseek" || pd.DefaultModel() != "deepseek-flash" {
		t.Fatalf("fake padrão: %v %v", pd, ok)
	}
	a := FromConfig(Config{Fake: true, Provedor: "anthropic"})
	pa, ok := a.IA()
	if !ok || pa.Name() != "anthropic" || pa.DefaultModel() != "claude-sonnet-5-5" {
		t.Fatalf("fake anthropic: %v %v", pa, ok)
	}
	if _, ok := a.providers["deepseek"]; ok {
		t.Fatal("com a Anthropic escolhida, o falso não finge ser a DeepSeek")
	}
	r, err := pa.Chat(context.Background(), Request{Messages: []Message{{Role: User, Content: "oi"}}})
	if err != nil || r.Model != "claude-sonnet-5-5" || r.Text == "" {
		t.Fatalf("resposta: %+v %v", r, err)
	}
}

// A Anthropic informa o cache lido fora de input_tokens: o razão espera a entrada total e, dentro dela, a parte do cache.
func TestIAV211UsoDaAnthropicComCache(t *testing.T) {
	srv, _ := capturar(t, `{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":50,"output_tokens":10,"cache_read_input_tokens":30,"cache_creation_input_tokens":5}}`)
	p := &Anthropic{APIKey: "k", Model: ModeloAnthropicChat, BaseURL: srv.URL}
	r, err := p.Chat(context.Background(), Request{Messages: []Message{{Role: User, Content: "oi"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Usage.InputTokens != 85 || r.Usage.CachedTokens != 30 || r.Usage.OutputTokens != 10 {
		t.Fatalf("uso: %+v", r.Usage)
	}
}
