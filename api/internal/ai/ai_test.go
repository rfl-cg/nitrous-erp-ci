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
