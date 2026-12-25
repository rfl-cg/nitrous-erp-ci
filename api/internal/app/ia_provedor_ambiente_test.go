package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
)

const chaveAnthropicTeste = "sk-ant-chave-secreta-de-teste"

// iaServidoresFalsos sobe um servidor no formato Anthropic e outro no formato OpenAI (DeepSeek); cada um conta as chamadas e guarda o último corpo.
type iaServidoresFalsos struct {
	anthropic, deepseek *httptest.Server
	nAnthropic, nDeep   atomic.Int32
	corpoAnthropic      atomic.Value // string
	chaveRecebida       atomic.Value // string
	modeloRecebido      atomic.Value // string
}

func novosServidoresIA(t *testing.T) *iaServidoresFalsos {
	t.Helper()
	s := &iaServidoresFalsos{}
	s.anthropic = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.nAnthropic.Add(1)
		b, _ := io.ReadAll(r.Body)
		s.corpoAnthropic.Store(string(b))
		s.chaveRecebida.Store(r.Header.Get("x-api-key"))
		var corpo struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(b, &corpo)
		s.modeloRecebido.Store(corpo.Model)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"Resposta de teste da Anthropic."}],"usage":{"input_tokens":50,"output_tokens":10,"cache_read_input_tokens":30}}`))
	}))
	s.deepseek = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.nDeep.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"deepseek-chat","choices":[{"message":{"content":"Resposta de teste da DeepSeek."}}],"usage":{"prompt_tokens":80,"completion_tokens":12}}`))
	}))
	t.Cleanup(func() { s.anthropic.Close(); s.deepseek.Close() })
	return s
}

// subirComIA sobe a API com a configuração de IA dada e devolve o cliente de uma empresa nova.
func subirComIA(t *testing.T, cfgIA ai.Config, nome string) (*harness, *client) {
	t.Helper()
	h := setup(t)
	a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, AI: cfgIA}, h.db)
	srv := httptest.NewServer(a.Router)
	t.Cleanup(srv.Close)
	h.srv = srv
	c, _ := h.empresa(nome)
	return h, c
}

// IA-V2-11: o servidor escolhe o provedor do Assistente por ambiente (NITROUS_IA_PROVEDOR). Nada chama a rede real.
func TestIAProvedorPorAmbiente(t *testing.T) {
	t.Run("padrão deepseek segue idêntico, mesmo com chave da Anthropic no ambiente", func(t *testing.T) {
		s := novosServidoresIA(t)
		_, c := subirComIA(t, ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekBaseURL: s.deepseek.URL + "/v1", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: s.anthropic.URL}, "Loja IA Padrao")
		r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
		expect(t, r, 200)
		var out map[string]any
		r.JSON(&out)
		if out["provedor"] != "deepseek" || out["resposta"] != "Resposta de teste da DeepSeek." || s.nAnthropic.Load() != 0 || s.nDeep.Load() != 1 {
			t.Fatalf("o padrão deveria ser a DeepSeek: %s (anthropic=%d deepseek=%d)", r.Body, s.nAnthropic.Load(), s.nDeep.Load())
		}
		var prov []map[string]any
		c.do("GET", "/v1/ia/provedores", nil).JSON(&prov)
		if prov[2]["nome"] != "deepseek" || prov[2]["padrao"] != true || prov[0]["nome"] != "anthropic" || prov[0]["padrao"] == true {
			t.Fatalf("catálogo: %v", prov)
		}
	})

	t.Run("anthropic escolhida pelo ambiente: modelo, chave só no cabeçalho e custo no razão", func(t *testing.T) {
		s := novosServidoresIA(t)
		h, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: s.anthropic.URL, DeepSeekKey: "k", DeepSeekBaseURL: s.deepseek.URL + "/v1"}, "Loja IA Anthropic")
		r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
		expect(t, r, 200)
		var out map[string]any
		r.JSON(&out)
		if out["provedor"] != "anthropic" || out["modelo"] != "claude-sonnet-5-5" || out["resposta"] != "Resposta de teste da Anthropic." || s.nDeep.Load() != 0 {
			t.Fatalf("deveria usar a Anthropic: %s", r.Body)
		}
		if s.modeloRecebido.Load() != "claude-sonnet-5-5" || s.chaveRecebida.Load() != chaveAnthropicTeste {
			t.Fatalf("pedido à Anthropic: modelo=%v chave=%v", s.modeloRecebido.Load(), s.chaveRecebida.Load())
		}
		// a chave nunca volta ao cliente, nem na conversa, nem no catálogo, nem no uso
		for _, rota := range []string{"/v1/ia/provedores", "/v1/ia/uso"} {
			if g := c.do("GET", rota, nil); strings.Contains(string(g.Body), chaveAnthropicTeste) {
				t.Fatalf("%s devolveu a chave", rota)
			}
		}
		if strings.Contains(string(r.Body), chaveAnthropicTeste) {
			t.Fatal("a conversa devolveu a chave")
		}
		if strings.Contains(s.corpoAnthropic.Load().(string), chaveAnthropicTeste) {
			t.Fatal("a chave foi no corpo do pedido (só vai no cabeçalho x-api-key)")
		}
		// razão: 80 tokens de entrada (50 + 30 lidos do cache), 10 de saída; Sonnet 5.5 = US$ 2 / 0,10 / 10 por milhão → ceil(203) micro-dólares
		var prov, modelo string
		var ent, cache, saida int
		var custo int64
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT provedor, modelo, tokens_entrada, tokens_cache, tokens_saida, custo_microusd FROM ia_gastos WHERE origem = 'assistente' AND estado = 'liquidado'`).Scan(&prov, &modelo, &ent, &cache, &saida, &custo); err != nil {
			t.Fatal(err)
		}
		if prov != "anthropic" || modelo != "claude-sonnet-5-5" || ent != 80 || cache != 30 || saida != 10 || custo != 203 {
			t.Fatalf("razão: %s %s ent=%d cache=%d saida=%d custo=%d", prov, modelo, ent, cache, saida, custo)
		}
		var uso map[string]any
		c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
		if uso["provedor_ligado"] != true {
			t.Fatalf("uso: %v", uso)
		}
		var prv []map[string]any
		c.do("GET", "/v1/ia/provedores", nil).JSON(&prv)
		if prv[0]["nome"] != "anthropic" || prv[0]["configurado"] != true || prv[0]["padrao"] != true || prv[0]["modelo"] != "claude-sonnet-5-5" || prv[2]["padrao"] == true {
			t.Fatalf("catálogo: %v", prv)
		}
	})

	t.Run("anthropic escolhida sem chave: IA desligada, sem pânico e sem cair na DeepSeek", func(t *testing.T) {
		s := novosServidoresIA(t)
		_, c := subirComIA(t, ai.Config{Provedor: "anthropic", DeepSeekKey: "k", DeepSeekBaseURL: s.deepseek.URL + "/v1"}, "Loja IA Sem Chave")
		r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
		if r.Status != 409 || !strings.Contains(string(r.Body), "ia_desligada") || !strings.Contains(string(r.Body), "chave da Anthropic") || s.nDeep.Load() != 0 {
			t.Fatalf("sem chave deveria dar 409 ia_desligada: %d %s (deepseek=%d)", r.Status, r.Body, s.nDeep.Load())
		}
		var uso map[string]any
		c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
		if uso["provedor_ligado"] != false {
			t.Fatalf("uso: %v", uso)
		}
	})

	t.Run("deepseek padrão sem chave dela: não usa a Anthropic", func(t *testing.T) {
		s := novosServidoresIA(t)
		_, c := subirComIA(t, ai.Config{AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: s.anthropic.URL}, "Loja IA Sem Deepseek")
		r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
		if r.Status != 409 || !strings.Contains(string(r.Body), "ia_desligada") || !strings.Contains(string(r.Body), "chave da DeepSeek") || s.nAnthropic.Load() != 0 {
			t.Fatalf("sem a chave da DeepSeek deveria dar 409 ia_desligada: %d %s", r.Status, r.Body)
		}
	})
}

// servidorAnthropicFixo responde sempre o mesmo corpo no formato Anthropic.
func servidorAnthropicFixo(t *testing.T, corpo string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(corpo))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// IA-V2-11 (revisão): uma linha de ia_precos vale mais que o preço no código; modelo sem preço em lugar nenhum cai no mais caro conhecido.
func TestIAV211PrecoDaTabelaVenceOPadrao(t *testing.T) {
	const modelo = "claude-sonnet-5-5-20990101" // o sufixo de data casa com o preço do código (US$ 2/0,10/10)
	resp := func(m string) string {
		return `{"model":"` + m + `","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":50,"output_tokens":10,"cache_read_input_tokens":30}}`
	}
	custoDe := func(t *testing.T, h *harness, m string) int64 {
		var custo int64
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT custo_microusd FROM ia_gastos WHERE origem = 'assistente' AND estado = 'liquidado' AND modelo = $1`, m).Scan(&custo); err != nil {
			t.Fatal(err)
		}
		return custo
	}
	conversar := func(t *testing.T, m, nome string) *harness {
		srv := servidorAnthropicFixo(t, resp(m))
		h, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, nome)
		expect(t, c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}), 200)
		return h
	}
	// Cada cenário sobe a própria API (setup trava o banco até o fim do subteste). Entrada total 80 (30 do cache), saída 10.
	t.Run("preço do código", func(t *testing.T) {
		// 50×2 + 30×0,10 + 10×10 = 203 micro-dólares
		h := conversar(t, modelo, "Loja IA Preco Padrao")
		if got := custoDe(t, h, modelo); got != 203 {
			t.Fatalf("preço do código: %d", got)
		}
	})
	t.Run("linha de ia_precos vence o código", func(t *testing.T) {
		srv := servidorAnthropicFixo(t, resp(modelo))
		h, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, "Loja IA Preco Tabela")
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO ia_precos (modelo, entrada_microusd_mtok, cache_microusd_mtok, saida_microusd_mtok) VALUES ($1, 5000000, 0, 20000000)`, modelo); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = h.db.Sys.Exec(context.Background(), `DELETE FROM ia_precos WHERE modelo = $1`, modelo) })
		expect(t, c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}), 200)
		// 50×5 + 30×0 + 10×20 = 450
		if got := custoDe(t, h, modelo); got != 450 {
			t.Fatalf("a linha de ia_precos deveria vencer o preço do código: %d", got)
		}
	})
	t.Run("modelo desconhecido usa o fallback", func(t *testing.T) {
		// nem tabela nem código: o mais caro conhecido, 50×1,32 + 30×0,0264 + 10×3,96 = 106,392 → 107
		h := conversar(t, "modelo-sem-preco", "Loja IA Preco Fallback")
		if got := custoDe(t, h, "modelo-sem-preco"); got != 107 {
			t.Fatalf("modelo sem preço deveria usar o fallback: %d", got)
		}
	})
}

// IA-V2-11 (revisão): recusa da Anthropic (stop_reason) vira mensagem amigável e libera a reserva do razão; max_tokens com texto responde.
func TestIAV211RecusaDaAnthropic(t *testing.T) {
	reservasEGastos := func(h *harness) (n int) {
		_ = h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM ia_gastos WHERE origem = 'assistente'`).Scan(&n)
		return n
	}
	for nome, corpo := range map[string]string{
		"refusal":          `{"model":"claude-sonnet-5-5","stop_reason":"refusal","content":[],"usage":{"input_tokens":20,"output_tokens":0}}`,
		"max_tokens vazio": `{"model":"claude-sonnet-5-5","stop_reason":"max_tokens","content":[],"usage":{"input_tokens":20,"output_tokens":2048}}`,
	} {
		t.Run(nome, func(t *testing.T) {
			srv := servidorAnthropicFixo(t, corpo)
			h, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, "Loja IA Recusa "+nome)
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
			if r.Status != 409 || !strings.Contains(string(r.Body), "O assistente não pôde responder a esse pedido.") || strings.Contains(string(r.Body), "não conseguiu responder agora") {
				t.Fatalf("esperava 409 amigável: %d %s", r.Status, r.Body)
			}
			if n := reservasEGastos(h); n != 0 {
				t.Fatalf("a reserva deveria ter sido liberada: %d linhas no razão", n)
			}
		})
	}
	srv := servidorAnthropicFixo(t, `{"model":"claude-sonnet-5-5","stop_reason":"max_tokens","content":[{"type":"text","text":"Resposta cortada."}],"usage":{"input_tokens":20,"output_tokens":2048}}`)
	_, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, "Loja IA Corte")
	r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "Resposta cortada.") {
		t.Fatalf("max_tokens com texto deveria responder: %s", r.Body)
	}
}
