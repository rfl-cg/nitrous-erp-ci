package app_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
)

// O assistente usa as mesmas ferramentas do MCP, dentro da empresa de quem pergunta.
func TestAssistenteIA(t *testing.T) {
	h := setup(t)
	chamadas := 0
	var ultimo string
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadas++
		b, _ := io.ReadAll(r.Body)
		ultimo = string(b)
		w.Header().Set("Content-Type", "application/json")
		if chamadas == 1 {
			// o modelo pede para buscar clientes
			w.Write([]byte(`{"model":"gpt-teste","choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"buscar_clientes","arguments":"{\"busca\":\"estilo\"}"}}]}}],"usage":{"prompt_tokens":50,"completion_tokens":10}}`))
			return
		}
		w.Write([]byte(`{"model":"gpt-teste","choices":[{"message":{"content":"Encontrei 1 cliente: Estilo e Cia."}}],"usage":{"prompt_tokens":80,"completion_tokens":12}}`))
	}))
	defer fakeLLM.Close()

	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true,
		AI: ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekBaseURL: fakeLLM.URL + "/v1"}}
	a := app.New(cfg, h.db)
	srv := httptest.NewServer(a.Router)
	defer srv.Close()
	h.srv = srv

	c, _ := h.empresa("Loja IA")
	expect(t, c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Estilo e Cia")), 201)
	outra, _ := h.empresa("Outra IA")
	expect(t, outra.do("POST", "/v1/clientes", clientePJ("62111444000151", "Estilo Secreto")), 201)

	var prov []map[string]any
	c.do("GET", "/v1/ia/provedores", nil).JSON(&prov)
	// IA-00: o Assistente usa só a DeepSeek (decisão do Rafael, 30/11/2026)
	if len(prov) != 4 || prov[2]["nome"] != "deepseek" || prov[2]["configurado"] != true || prov[2]["padrao"] != true || prov[0]["configurado"] != false {
		t.Fatalf("provedores: %v", prov)
	}

	r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "Quais clientes têm 'estilo' no nome?"})
	expect(t, r, 200)
	var out map[string]any
	r.JSON(&out)
	if out["resposta"] != "Encontrei 1 cliente: Estilo e Cia." || out["provedor"] != "deepseek" || out["ferramentas"].([]any)[0] != "buscar_clientes" {
		t.Fatalf("resposta: %s", r.Body)
	}
	// a ferramenta rodou com o tenant de quem perguntou: só o cliente da própria empresa
	if !strings.Contains(ultimo, "Estilo e Cia") || strings.Contains(ultimo, "Estilo Secreto") {
		t.Fatalf("resultado da ferramenta vazou ou faltou: %s", ultimo)
	}
	// o assistente nunca recebe a ferramenta que grava: só as de leitura e as «propor_*» (que apenas registram uma proposta)
	var req map[string]any
	_ = json.Unmarshal([]byte(ultimo), &req)
	nomes, _ := json.Marshal(req["tools"])
	if strings.Contains(string(nomes), `"name":"criar_cliente"`) || strings.Contains(string(nomes), `"name":"emitir_nfe"`) || !strings.Contains(string(nomes), "buscar_clientes") {
		t.Fatalf("ferramentas oferecidas: %s", nomes)
	}

	// sem permissão ia.usar → 403 (grupo Vendedor)
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	vendedor := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vendedor = g["id"].(string)
		}
	}
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vend", "email": "vend@ia.com", "lojas": []string{me["loja_atual"].(map[string]any)["id"].(string)},
		"acesso": map[string]any{"permitir": true, "grupo_id": vendedor, "senha": "vendedor-123"}}), 201)
	lr := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "vend@ia.com", "senha": "vendedor-123"})
	v := &client{h: h, token: lr.M()["access_token"].(string)}
	expect(t, v.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}), 403)
}
