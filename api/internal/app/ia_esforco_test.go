package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/config"
)

// IA-ESFORCO-62: a empresa escolhe o esforço de raciocínio do chat do Assistente. «Padrão» manda o pedido de sempre; os outros níveis mudam só
// o chat do sistema. Nada chama a rede real.

func respPensada(texto string) string {
	b, _ := json.Marshal(texto)
	return `{"model":"deepseek-flash","choices":[{"finish_reason":"stop","message":{"content":` + string(b) + `,"reasoning_content":"RACIOCINIO-SECRETO"}}],"usage":{"prompt_tokens":60,"completion_tokens":500}}`
}

type configEsforco struct {
	Esforco  string `json:"esforco"`
	ModeloIA struct {
		Provedor string   `json:"provedor"`
		Modelo   string   `json:"modelo"`
		Aceitos  []string `json:"aceitos"`
		Motivo   string   `json:"motivo"`
	} `json:"modelo_ia"`
}

func corpoEsforco(e string) map[string]any {
	return map[string]any{"ligada": true, "teto_microusd": 5_000_000, "reserva_resumo_microusd": 0, "esforco": e}
}

func TestIAEsforco(t *testing.T) {
	h := setup(t)
	l := &llmFalso{}
	l.roteiro = func(_ int, req map[string]any) string {
		if req["stream"] == true {
			return `data: {"model":"deepseek-flash","choices":[{"delta":{"reasoning_content":"RACIOCINIO-SECRETO"}}]}` + "\n\n" +
				`data: {"choices":[{"delta":{"content":"Pronto."}}]}` + "\n\n" +
				`data: {"choices":[],"usage":{"prompt_tokens":60,"completion_tokens":500}}` + "\n\ndata: [DONE]\n\n"
		}
		return respPensada("Resposta.")
	}
	novoAppAtendente(t, h, l, func(c *config.Config) { c.AI.DeepSeekModel = "deepseek-flash" })
	c, _ := h.empresa("Esforco IA A")
	outra, _ := h.empresa("Esforco IA B")

	ultimo := func() map[string]any {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.reqs[len(l.reqs)-1]
	}
	conversa := func(cl *client) map[string]any {
		t.Helper()
		r := cl.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
		expect(t, r, 200)
		if strings.Contains(string(r.Body), "RACIOCINIO") {
			t.Fatalf("o raciocínio voltou ao cliente: %s", r.Body)
		}
		return ultimo()
	}
	confere := func(req map[string]any, esforco any, limite float64) {
		t.Helper()
		if req["reasoning_effort"] != esforco || req["max_tokens"] != limite {
			t.Fatalf("pedido: reasoning_effort=%v max_tokens=%v (quer %v e %v)", req["reasoning_effort"], req["max_tokens"], esforco, limite)
		}
		if _, tem := req["thinking"]; tem {
			t.Fatal("thinking não é enviado à DeepSeek")
		}
	}
	ler := func(cl *client) configEsforco {
		var cfg configEsforco
		cl.do("GET", "/v1/ia/config", nil).JSON(&cfg)
		return cfg
	}

	// padrão: nada muda no pedido
	cfg := ler(c)
	if cfg.Esforco != "padrao" || cfg.ModeloIA.Modelo != "deepseek-flash" || cfg.ModeloIA.Provedor != "deepseek" || len(cfg.ModeloIA.Aceitos) != 5 || cfg.ModeloIA.Motivo != "" {
		t.Fatalf("padrão: %+v", cfg)
	}
	confere(conversa(c), nil, 2048)
	if r := c.do("POST", "/v1/ia/conversar/stream", map[string]any{"mensagem": "oi"}); r.Status != 409 || !strings.Contains(string(r.Body), "ia_stream_desligado") {
		t.Fatalf("sem o recurso e no padrão o fluxo segue desligado: %d %s", r.Status, r.Body)
	}

	// cada nível vale na pergunta seguinte
	for _, n := range []struct {
		nivel, palavra string
		limite         float64
	}{{"rapido", "none", 2048}, {"baixo", "low", 4096}, {"maximo", "max", 16384}, {"alto", "high", 8192}} {
		expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco(n.nivel)), 200)
		if ler(c).Esforco != n.nivel {
			t.Fatalf("não gravou %s", n.nivel)
		}
		confere(conversa(c), n.palavra, n.limite)
	}
	// omitir o campo mantém o nível; a outra empresa segue no padrão (isolamento)
	expect(t, c.do("PUT", "/v1/ia/config", map[string]any{"ligada": true, "teto_microusd": 5_000_000, "reserva_resumo_microusd": 0}), 200)
	if ler(c).Esforco != "alto" || ler(outra).Esforco != "padrao" {
		t.Fatalf("manter/isolamento: %q %q", ler(c).Esforco, ler(outra).Esforco)
	}
	confere(conversa(outra), nil, 2048)

	var uso struct {
		Esforco string `json:"esforco"`
		Modelo  string `json:"modelo"`
		Gasto   int64  `json:"gasto_microusd"`
	}
	c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
	if uso.Esforco != "alto" || uso.Modelo != "deepseek-flash" || uso.Gasto <= 0 {
		t.Fatalf("uso: %+v", uso)
	}
	// o raciocínio não vai para o histórico
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM ia_mensagens WHERE conteudo LIKE '%RACIOCINIO%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("raciocínio no histórico: %d %v", n, err)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'ia' AND acao = 'config' AND dados::text LIKE '%"esforco": "alto"%'`).Scan(&n); err != nil || n == 0 {
		t.Fatalf("auditoria do esforço: %d %v", n, err)
	}

	// em fluxo, sem o recurso «stream», o esforço que pensa libera a rota; o raciocínio não sai
	st, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": "pergunta em fluxo"})
	defer fechar()
	if st != 200 {
		t.Fatalf("fluxo com esforço alto: %d", st)
	}
	fim := false
	for e, ok := prox(); ok && !fim; e, ok = prox() {
		if strings.Contains(string(e.Dados), "RACIOCINIO") {
			t.Fatalf("o raciocínio saiu no fluxo: %s", e.Dados)
		}
		fim = e.Nome == "fim"
	}
	if !fim {
		t.Fatal("o fluxo não terminou")
	}
	confere(ultimo(), "high", 8192)

	// o WhatsApp segue no padrão, mesmo com o nível escolhido
	liberarWhatsApp(t, c, true)
	aceitarAtendente(t, h, c, celAt1)
	l.zerar()
	if resp := diz(t, h, celAt1, "quanto temos em estoque?"); resp == "" || l.chamadas() == 0 {
		t.Fatalf("o atendente não respondeu: %q", resp)
	}
	confere(ultimo(), nil, 2048)
	if ler(c).Esforco != "alto" {
		t.Fatal("ligar o WhatsApp não muda o esforço")
	}

	// valor inválido, sem permissão e chave de API
	expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco("medio")), 422)
	sem, _ := usuarioComPerms(t, h, c, "Sem config", "semconfig@esforco.nitrous.test", []string{"ia.usar"})
	expect(t, sem.do("PUT", "/v1/ia/config", corpoEsforco("rapido")), 403)
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read", "mcp:write"}})
	expect(t, r, 201)
	chave := r.M()["chave"].(string)
	if g := (&client{h: h, token: chave}).do("PUT", "/v1/ia/config", corpoEsforco("rapido")); g.Status < 400 {
		t.Fatalf("chave de API não muda o esforço: %d", g.Status)
	}
	if ler(c).Esforco != "alto" {
		t.Fatal("o nível mudou sem permissão")
	}
	// o MCP lê o nível pelo mesmo service
	s := h.sessaoMCP(t, c, "mcp:read")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "ia_uso"})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"esforco":"alto"`) || !strings.Contains(textoMCP(res), `"modelo":"deepseek-flash"`) {
		t.Fatalf("ia_uso: %v %+v", err, res)
	}
}

// O teto do dia vale com o pior caso do nível: o esforço máximo não cabe onde o padrão cabe. E o limite gasto só pensando é cobrado.
func TestIAEsforcoTetoECusto(t *testing.T) {
	h := setup(t)
	l := &llmFalso{}
	vazia := false
	l.roteiro = func(int, map[string]any) string {
		if vazia {
			return `{"model":"deepseek-flash","choices":[{"finish_reason":"length","message":{"content":""}}],"usage":{"prompt_tokens":100,"completion_tokens":4096}}`
		}
		return respPensada("Resposta.")
	}
	novoAppAtendente(t, h, l, func(c *config.Config) { c.AI.DeepSeekModel = "deepseek-flash" })
	c, _ := h.empresa("Esforco IA Teto")
	pergunta := map[string]any{"mensagem": "oi", "usar_ferramentas": false}
	corpo := corpoEsforco("maximo")
	corpo["teto_microusd"] = 10_000
	expect(t, c.do("PUT", "/v1/ia/config", corpo), 200)
	if r := c.do("POST", "/v1/ia/conversar", pergunta); r.Status != 409 || !strings.Contains(string(r.Body), "teto_ia") || l.chamadas() != 0 {
		t.Fatalf("o pior caso do máximo não cabe no teto: %d %s", r.Status, r.Body)
	}
	corpo["esforco"] = "padrao"
	expect(t, c.do("PUT", "/v1/ia/config", corpo), 200)
	expect(t, c.do("POST", "/v1/ia/conversar", pergunta), 200)

	vazia = true
	corpo["esforco"], corpo["teto_microusd"] = "baixo", 5_000_000
	expect(t, c.do("PUT", "/v1/ia/config", corpo), 200)
	if r := c.do("POST", "/v1/ia/conversar", pergunta); r.Status != 409 || !strings.Contains(string(r.Body), "atingiu o limite de processamento antes de responder") {
		t.Fatalf("limite gasto pensando: %d %s", r.Status, r.Body)
	}
	var saida int
	var custo int64
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tokens_saida, custo_microusd FROM ia_gastos WHERE estado = 'liquidado' AND tokens_saida = 4096`).Scan(&saida, &custo); err != nil || custo < 4915 {
		t.Fatalf("o raciocínio cobrado fica no razão: %d %d %v", saida, custo, err)
	}
}

// O padrão do código (produção, sem NITROUS_AI_DEEPSEEK_MODEL) é o nome antigo. Aqui o endereço não é o da DeepSeek, então «Padrão» manda o
// nome como está e só o nível escolhido usa o flash; na API oficial o nome antigo vai como flash sem pensar (TestEsforcoNomeAntigoVaiComoFlashSemPensar).
func TestIAEsforcoModeloDoCodigo(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(int, map[string]any) string { return respTexto("Resposta.") }}
	novoAppIA(t, h, l)
	c, _ := h.empresa("Esforco IA Codigo")
	pede := func() map[string]any {
		t.Helper()
		expect(t, c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}), 200)
		return l.reqs[len(l.reqs)-1]
	}
	ler := func() (cfg configEsforco) {
		c.do("GET", "/v1/ia/config", nil).JSON(&cfg)
		return cfg
	}
	if cfg := ler(); cfg.ModeloIA.Modelo != "deepseek-chat" || len(cfg.ModeloIA.Aceitos) != 5 {
		t.Fatalf("padrão do código: %+v", cfg)
	}
	req := pede()
	if _, tem := req["reasoning_effort"]; tem || req["model"] != "deepseek-chat" || req["max_tokens"] != float64(2048) {
		t.Fatalf("«Padrão» tem de ser o pedido de sempre: %v %v %v", req["model"], req["reasoning_effort"], req["max_tokens"])
	}
	expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco("alto")), 200)
	if cfg := ler(); cfg.ModeloIA.Modelo != "deepseek-flash" {
		t.Fatalf("modelo em uso com nível: %+v", cfg)
	}
	if req = pede(); req["model"] != "deepseek-flash" || req["reasoning_effort"] != "high" {
		t.Fatalf("nível escolhido: %v %v", req["model"], req["reasoning_effort"])
	}
	expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco("padrao")), 200)
	if req = pede(); req["model"] != "deepseek-chat" || req["reasoning_effort"] != nil {
		t.Fatalf("voltar ao padrão volta ao pedido de sempre: %v %v", req["model"], req["reasoning_effort"])
	}
}

// Modelo que não aceita o ajuste: nada é oferecido nem enviado, e um nível gravado antes da troca de modelo não trava o salvamento.
func TestIAEsforcoModeloSemSuporte(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(int, map[string]any) string { return respTexto("Resposta.") }}
	novoAppAtendente(t, h, l, func(c *config.Config) { c.AI.DeepSeekModel = "modelo-sem-ajuste" })
	c, _ := h.empresa("Esforco IA Antigo")
	var cfg configEsforco
	c.do("GET", "/v1/ia/config", nil).JSON(&cfg)
	if cfg.ModeloIA.Modelo != "modelo-sem-ajuste" || len(cfg.ModeloIA.Aceitos) != 1 || cfg.ModeloIA.Aceitos[0] != "padrao" || !strings.Contains(cfg.ModeloIA.Motivo, "não permite escolher") {
		t.Fatalf("modelo sem suporte: %+v", cfg)
	}
	expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco("alto")), 422)
	expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco("padrao")), 200)
	execSys(t, h, `UPDATE ia_config SET esforco = 'alto'`)
	var tudo map[string]any
	c.do("GET", "/v1/ia/config", nil).JSON(&tudo)
	expect(t, c.do("PUT", "/v1/ia/config", tudo), 200)
	expect(t, c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}), 200)
	req := l.reqs[len(l.reqs)-1]
	if _, tem := req["reasoning_effort"]; tem || req["max_tokens"] != float64(2048) {
		t.Fatalf("o nível sem suporte não é enviado: %v %v", req["reasoning_effort"], req["max_tokens"])
	}
	var uso struct {
		Esforco string `json:"esforco"`
	}
	c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
	if uso.Esforco != "padrao" {
		t.Fatalf("o uso mostra o nível em vigor: %q", uso.Esforco)
	}
}

// Sem a chave do provedor não há o que ajustar.
func TestIAEsforcoSemChave(t *testing.T) {
	_, c := subirComIA(t, ai.Config{Default: "deepseek"}, "Esforco IA Sem Chave")
	var cfg configEsforco
	c.do("GET", "/v1/ia/config", nil).JSON(&cfg)
	if cfg.ModeloIA.Modelo != "" || len(cfg.ModeloIA.Aceitos) != 1 || !strings.Contains(cfg.ModeloIA.Motivo, "chave da DeepSeek") {
		t.Fatalf("sem chave: %+v", cfg)
	}
	expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco("alto")), 422)
}
