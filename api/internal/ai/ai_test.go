package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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

// IA-V2-11 (revisão): o «padrão» do catálogo só segue o provedor do Assistente quando NITROUS_IA_PROVEDOR está preenchida; vazia vale a regra antiga (Get("")).
func TestIAV211CatalogoPadraoSemVariavel(t *testing.T) {
	padrao := func(r *Registry) string {
		for _, i := range r.Catalogo() {
			if i.Padrao {
				return i.Nome
			}
		}
		return ""
	}
	// Variável vazia: o padrão de Get("") — aqui NITROUS_AI_PADRAO=openai, mesmo com a DeepSeek também configurada.
	if got := padrao(FromConfig(Config{Default: "openai", OpenAIKey: "o", DeepSeekKey: "d"})); got != "openai" {
		t.Fatalf("sem variável o padrão seguia Get(\"\"): %q", got)
	}
	// Padrão antigo não configurado: Get("") cai no primeiro configurado (ordem alfabética).
	if got := padrao(FromConfig(Config{OpenAIKey: "o", DeepSeekKey: "d"})); got != "deepseek" {
		t.Fatalf("fallback do Get(\"\"): %q", got)
	}
	if got := padrao(FromConfig(Config{})); got != "" {
		t.Fatalf("sem provedor não há padrão: %q", got)
	}
	// Com a variável preenchida, o escolhido marca o padrão.
	if got := padrao(FromConfig(Config{Default: "openai", OpenAIKey: "o", AnthropicKey: "a", Provedor: "anthropic"})); got != "anthropic" {
		t.Fatalf("com a variável o padrão é o escolhido: %q", got)
	}
}

func chatAnthropic(t *testing.T, resposta string, msgs ...Message) (Response, *map[string]any, error) {
	t.Helper()
	srv, corpo := capturar(t, resposta)
	p := &Anthropic{APIKey: "k", Model: ModeloAnthropicChat, BaseURL: srv.URL}
	if len(msgs) == 0 {
		msgs = []Message{{Role: User, Content: "oi"}}
	}
	r, err := p.Chat(context.Background(), Request{Messages: msgs})
	return r, corpo, err
}

// stop_reason «refusal» vira o erro tipado (mensagem amigável); «max_tokens» sem texto idem; com texto devolve o texto como antes.
func TestIAV211AnthropicStopReason(t *testing.T) {
	_, _, err := chatAnthropic(t, `{"model":"m","stop_reason":"refusal","content":[],"usage":{"input_tokens":5,"output_tokens":0}}`)
	if !errors.Is(err, ErrSemResposta) || err.Error() != "O assistente não pôde responder a esse pedido." {
		t.Fatalf("refusal: %v", err)
	}
	// recusa que veio com um pedaço de texto também é recusa
	if _, _, err = chatAnthropic(t, `{"model":"m","stop_reason":"refusal","content":[{"type":"text","text":"não posso"}],"usage":{}}`); !errors.Is(err, ErrSemResposta) {
		t.Fatalf("refusal com texto: %v", err)
	}
	if _, _, err = chatAnthropic(t, `{"model":"m","stop_reason":"max_tokens","content":[],"usage":{"input_tokens":5,"output_tokens":2048}}`); !errors.Is(err, ErrSemResposta) {
		t.Fatalf("max_tokens vazio: %v", err)
	}
	r, _, err := chatAnthropic(t, `{"model":"m","stop_reason":"max_tokens","content":[{"type":"text","text":"resposta cortada"}],"usage":{"input_tokens":5,"output_tokens":2048}}`)
	if err != nil || r.Text != "resposta cortada" {
		t.Fatalf("max_tokens com texto: %+v %v", r, err)
	}
	r, _, err = chatAnthropic(t, `{"model":"m","stop_reason":"end_turn","content":[{"type":"text","text":"ok"}],"usage":{}}`)
	if err != nil || r.Text != "ok" {
		t.Fatalf("end_turn: %+v %v", r, err)
	}
}

// Mensagem do assistente sem texto e sem ferramenta não vai como «content: []» (a Anthropic recusa).
func TestIAV211AnthropicSemMensagemVazia(t *testing.T) {
	_, corpo, err := chatAnthropic(t, `{"model":"m","content":[{"type":"text","text":"ok"}],"usage":{}}`,
		Message{Role: User, Content: "oi"}, Message{Role: Assistant}, Message{Role: User, Content: "e então?"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range (*corpo)["messages"].([]any) {
		mm := m.(map[string]any)
		if c, ok := mm["content"].([]any); ok && len(c) == 0 {
			t.Fatalf("content vazio enviado: %v", *corpo)
		}
		if mm["role"] == "assistant" {
			t.Fatalf("mensagem vazia do assistente não deveria ir: %v", *corpo)
		}
	}
}

// Os blocos de raciocínio de uma rodada de ferramenta voltam sem mudança, antes do tool_use, na rodada seguinte do mesmo laço.
func TestIAV211AnthropicPreservaRaciocinio(t *testing.T) {
	const pensar = `{"type":"thinking","thinking":"vou consultar","signature":"AbC123=="}`
	const oculto = `{"type":"redacted_thinking","data":"EqQB"}`
	r, _, err := chatAnthropic(t, `{"model":"m","stop_reason":"tool_use","content":[`+pensar+`,`+oculto+`,{"type":"tool_use","id":"t1","name":"buscar","input":{"q":1}}],"usage":{}}`)
	if err != nil || len(r.ToolCalls) != 1 || len(r.Bruto) == 0 {
		t.Fatalf("resposta: %+v %v", r, err)
	}
	// segunda chamada: a mensagem do assistente leva Bruto de volta
	_, corpo, err := chatAnthropic(t, `{"model":"m","content":[{"type":"text","text":"pronto"}],"usage":{}}`,
		Message{Role: User, Content: "oi"},
		Message{Role: Assistant, ToolCalls: r.ToolCalls, Bruto: r.Bruto},
		Message{Role: ToolRole, ToolCallID: "t1", Content: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	msgs := (*corpo)["messages"].([]any)
	blocos := msgs[1].(map[string]any)["content"].([]any)
	if len(blocos) != 3 || blocos[2].(map[string]any)["type"] != "tool_use" {
		t.Fatalf("blocos: %v", blocos)
	}
	got0, _ := json.Marshal(blocos[0])
	got1, _ := json.Marshal(blocos[1])
	var w0, w1 any
	_ = json.Unmarshal([]byte(pensar), &w0)
	_ = json.Unmarshal([]byte(oculto), &w1)
	e0, _ := json.Marshal(w0)
	e1, _ := json.Marshal(w1)
	if string(got0) != string(e0) || string(got1) != string(e1) {
		t.Fatalf("raciocínio alterado: %s %s", got0, got1)
	}
	// o laço do agente carrega Bruto de uma volta para a seguinte
	var visto []Message
	prov := provedorRoteiro(func(req Request) Response {
		visto = req.Messages
		if len(req.Messages) == 1 {
			return Response{ToolCalls: []ToolCall{{ID: "t1", Name: "buscar", Args: json.RawMessage(`{}`)}}, Bruto: json.RawMessage(`[` + pensar + `]`)}
		}
		return Response{Text: "fim"}
	})
	tools := []ToolDef{{Tool: Tool{Name: "buscar", Schema: json.RawMessage(`{}`)}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) { return "x", nil }}}
	if _, err := Run(context.Background(), prov, Request{Messages: []Message{{Role: User, Content: "oi"}}}, tools, 3); err != nil {
		t.Fatal(err)
	}
	if len(visto) != 3 || len(visto[1].Bruto) == 0 {
		t.Fatalf("o laço perdeu o raciocínio: %+v", visto)
	}
}

type provedorRoteiro func(Request) Response

func (provedorRoteiro) Name() string         { return "roteiro" }
func (provedorRoteiro) DefaultModel() string { return "m" }
func (f provedorRoteiro) Chat(_ context.Context, req Request) (Response, error) {
	return f(req), nil
}

// DeepSeek: Bruto não vai no corpo (o formato OpenAI nem conhece o campo).
func TestIAV211DeepSeekIgnoraBruto(t *testing.T) {
	srv, corpo := capturar(t, `{"model":"d","choices":[{"message":{"content":"ok"}}],"usage":{}}`)
	p := &OpenAICompat{ID: "deepseek", APIKey: "k", Model: "d", BaseURL: srv.URL}
	if _, err := p.Chat(context.Background(), Request{Messages: []Message{{Role: User, Content: "oi"}, {Role: Assistant, Content: "x", Bruto: json.RawMessage(`[{"type":"thinking"}]`)}}}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(*corpo)
	if strings.Contains(string(b), "thinking") {
		t.Fatalf("a DeepSeek recebeu o raciocínio: %s", b)
	}
}

func TestIAV211MensagemIADesligada(t *testing.T) {
	ds, an := FromConfig(Config{}), FromConfig(Config{Provedor: "anthropic"})
	if got := ds.MsgIADesligada("Peça ao administrador do sistema."); got != "O Assistente não está configurado: falta a chave da DeepSeek. Peça ao administrador do sistema." {
		t.Fatalf("texto da DeepSeek mudou: %q", got)
	}
	if an.DicaIA() != "chave da Anthropic" || ds.DicaIA() != "chave da DeepSeek" {
		t.Fatalf("dica: %q %q", an.DicaIA(), ds.DicaIA())
	}
}
