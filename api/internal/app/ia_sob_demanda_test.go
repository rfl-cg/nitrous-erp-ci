package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/app"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/assistente/avaliacao"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

// contarLeituraDeepSeek conta quantas ferramentas de leitura/busca (excluindo propor_*) foram enviadas num pedido OpenAI/DeepSeek.
func contarLeituraDeepSeek(req map[string]any) (nomes []string, leituraEBusca int) {
	ts, _ := req["tools"].([]any)
	for _, x := range ts {
		m, _ := x.(map[string]any)
		fn, _ := m["function"].(map[string]any)
		nome, _ := fn["name"].(string)
		nomes = append(nomes, nome)
		if !strings.HasPrefix(nome, "propor_") {
			leituraEBusca++
		}
	}
	return nomes, leituraEBusca
}

// IA-V2-01: integração completa na DeepSeek com o catálogo real do MCP (~495 ferramentas de leitura).
// Com o recurso desligado, envia todas (regra 11). Com sob_demanda ligado, envia núcleo ≤ 15 + buscar_ferramentas,
// prioriza o módulo da tela e descobre/executa ferramenta real fora do núcleo na 2ª rodada.
func TestIAV201SobDemandaDeepSeek(t *testing.T) {
	h := setup(t)
	var passo int
	l := &llmFalso{roteiro: func(_ int, req map[string]any) string {
		passo++
		switch passo {
		case 1:
			return respTexto("Tudo certo sem sob demanda.")
		case 2:
			// Com sob_demanda ligado na tela /fiscal: descobre ferramenta fora do núcleo (ex.: listar_lojas) via buscar_ferramentas
			return respFerramenta(assistente.NomeBuscaFerramentas, map[string]any{"consulta": "lojas filiais", "modulo": "sistema"})
		case 3:
			// Agora listar_lojas foi ativada no laço: chama a ferramenta real do MCP
			return respFerramenta("listar_lojas", map[string]any{})
		default:
			return respTexto("A loja Matriz está cadastrada.")
		}
	}}
	novoAppIA(t, h, l)
	c, _ := h.empresa("Loja IA Sob Demanda DeepSeek")

	// 1) Desligado (padrão): todas as ferramentas de leitura vão ao provedor, sem buscar_ferramentas.
	expect(t, c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}), 200)
	nomesOff, nOff := contarLeituraDeepSeek(l.reqs[0])
	if nOff < 100 || slices.Contains(nomesOff, assistente.NomeBuscaFerramentas) {
		t.Fatalf("desligado deveria manter comportamento de antes (n=%d, temBusca=%v)", nOff, slices.Contains(nomesOff, assistente.NomeBuscaFerramentas))
	}

	// 2) Ligado: núcleo ≤ 15 (com ferramentas fiscais por causa da tela /fiscal/nfe) + buscar_ferramentas;
	// 1ª rodada busca listar_lojas, 2ª rodada chama listar_lojas e responde.
	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"sob_demanda"}}), 200)
	r := c.do("POST", "/v1/ia/conversar", map[string]any{
		"mensagem": "quantas lojas temos cadastradas?",
		"contexto": map[string]any{"rota": "/fiscal/nfe", "titulo": "Notas de produtos"},
	})
	expect(t, r, 200)
	nomes1, n1 := contarLeituraDeepSeek(l.reqs[1])
	if n1 > 15 {
		t.Fatalf("núcleo + busca ultrapassou 15 ferramentas: %d (%v)", n1, nomes1)
	}
	if !slices.Contains(nomes1, assistente.NomeBuscaFerramentas) {
		t.Fatalf("faltou buscar_ferramentas na 1ª rodada: %v", nomes1)
	}
	if !slices.Contains(nomes1, "listar_notas_fiscais") {
		t.Fatalf("tela /fiscal/nfe deveria colocar listar_notas_fiscais no núcleo: %v", nomes1)
	}
	if slices.Contains(nomes1, "listar_lojas") {
		t.Fatalf("listar_lojas não deveria estar no núcleo da tela /fiscal/nfe: %v", nomes1)
	}
	nomes2, _ := contarLeituraDeepSeek(l.reqs[2])
	if !slices.Contains(nomes2, "listar_lojas") {
		t.Fatalf("listar_lojas deveria ter sido ativada na 2ª rodada após buscar_ferramentas: %v", nomes2)
	}
	if !strings.Contains(l.corpo(1), "buscar_ferramentas") {
		t.Fatalf("prompt deveria orientar sobre buscar_ferramentas")
	}
	var out map[string]any
	r.JSON(&out)
	if out["resposta"] != "A loja Matriz está cadastrada." {
		t.Fatalf("resposta final inesperada: %v", out)
	}
}

// IA-V2-01: integração completa na Anthropic com defer_loading + tool_search_tool_bm25_20251119 + cabeçalho beta.
func TestIAV201SobDemandaAnthropic(t *testing.T) {
	var mu sync.Mutex
	var reqs [][]byte
	var betas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, b)
		betas = append(betas, r.Header.Get("anthropic-beta"))
		n := len(reqs)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_, _ = w.Write([]byte(`{"model":"claude-sonnet-5-5","content":[` +
				`{"type":"server_tool_use","id":"srvtoolu_1","name":"tool_search_tool_bm25","input":{"query":"listar lojas"}},` +
				`{"type":"tool_search_tool_result","tool_use_id":"srvtoolu_1","content":{"type":"tool_search_tool_search_result","tool_references":[{"type":"tool_reference","tool_name":"listar_lojas"}]}},` +
				`{"type":"tool_use","id":"tu1","name":"listar_lojas","input":{}}` +
				`],"usage":{"input_tokens":80,"output_tokens":20}}`))
			return
		}
		_, _ = w.Write([]byte(`{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"A loja Matriz está cadastrada."}],"usage":{"input_tokens":90,"output_tokens":10}}`))
	}))
	t.Cleanup(srv.Close)
	_, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, "Loja IA Sob Demanda Anthropic")

	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"sob_demanda"}}), 200)
	r := c.do("POST", "/v1/ia/conversar", map[string]any{
		"mensagem": "quantas lojas temos?",
		"contexto": map[string]any{"rota": "/vendas", "titulo": "Vendas"},
	})
	expect(t, r, 200)
	mu.Lock()
	defer mu.Unlock()
	if len(reqs) != 2 {
		t.Fatalf("esperava 2 rodadas na Anthropic, houve %d", len(reqs))
	}
	if !strings.Contains(betas[0], "advanced-tool-use-2025-11-20") {
		t.Fatalf("faltou cabeçalho beta advanced-tool-use: %q", betas[0])
	}
	var parsed struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(reqs[0], &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Tools[0]["type"] != "tool_search_tool_bm25_20251119" {
		t.Fatalf("faltou tool_search_tool_bm25 no início: %v", parsed.Tools[0])
	}
	nucleoLeitura, adiadas := 0, 0
	for _, tm := range parsed.Tools[1:] {
		nome, _ := tm["name"].(string)
		if nome == assistente.NomeBuscaFerramentas {
			t.Fatal("Anthropic não deve receber buscar_ferramentas local")
		}
		if strings.HasPrefix(nome, "propor_") {
			continue
		}
		if tm["defer_loading"] == true {
			adiadas++
		} else {
			nucleoLeitura++
		}
	}
	if nucleoLeitura == 0 || nucleoLeitura > 15 || adiadas < 100 {
		t.Fatalf("Anthropic defer_loading inválido: nucleoLeitura=%d adiadas=%d", nucleoLeitura, adiadas)
	}
	if !strings.Contains(string(reqs[1]), `"server_tool_use"`) || !strings.Contains(string(reqs[1]), `"tool_search_tool_result"`) {
		t.Fatalf("2ª rodada não preservou os blocos de busca nativa: %s", reqs[1])
	}
}

// IA-V2-01 + PERM-36: com PerfilIA ativo restringindo a apenas «vendas», nem o núcleo nem a busca (DeepSeek) nem defer_loading (Anthropic)
// jamais expõem ou encontram ferramentas de módulos proibidos (como financeiro ou fiscal).
func TestIAV201SobDemandaRespeitaPerfilIA(t *testing.T) {
	t.Run("DeepSeek com PerfilIA so vendas", func(t *testing.T) {
		h := setup(t)
		var passo int
		l := &llmFalso{roteiro: func(_ int, _ map[string]any) string {
			passo++
			switch passo {
			case 1:
				// Tenta buscar ferramenta proibida do financeiro
				return respFerramenta(assistente.NomeBuscaFerramentas, map[string]any{"consulta": "listar_contas_a_pagar", "modulo": "financeiro"})
			case 2:
				// Tenta buscar ferramenta permitida de vendas fora do núcleo
				return respFerramenta(assistente.NomeBuscaFerramentas, map[string]any{"consulta": "metas ranking"})
			default:
				return respTexto("Só encontrei consultas de vendas.")
			}
		}}
		novoAppIA(t, h, l)
		c, email := h.empresa("IA Perfil Sob Demanda DeepSeek")
		x := p22{h: h, admin: c, tenant: tenantDe(t, h, email)}
		expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"sob_demanda"}}), 200)
		expect(t, c.do("PUT", "/v1/acesso/ia?sujeito_tipo=empresa", map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 0}), 200)
		expect(t, c.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
		x.modo(t, `{"ia":"ativo"}`)

		r := c.do("POST", "/v1/ia/conversar", map[string]any{
			"mensagem": "veja minhas contas a pagar e o ranking de metas",
			"contexto": map[string]any{"rota": "/financeiro/contas-a-pagar", "titulo": "Contas a pagar"},
		})
		expect(t, r, 200)
		nomes0, n0 := contarLeituraDeepSeek(l.reqs[0])
		if n0 > 15 {
			t.Fatalf("núcleo + busca > 15: %d", n0)
		}
		if slices.Contains(nomes0, "listar_contas_a_pagar") || slices.Contains(nomes0, "resumo_financeiro") {
			t.Fatalf("ferramenta proibida entrou no núcleo: %v", nomes0)
		}
		// Após buscar financeiro: nada proibido apareceu nem nas ferramentas nem no retorno da busca
		nomes1, _ := contarLeituraDeepSeek(l.reqs[1])
		if slices.Contains(nomes1, "listar_contas_a_pagar") {
			t.Fatalf("busca ativou ferramenta proibida: %v", nomes1)
		}
		if strings.Contains(l.corpo(1), `"nome":"listar_contas_a_pagar"`) {
			t.Fatalf("busca devolveu ferramenta proibida no resultado: %s", l.corpo(1))
		}
		// Após buscar metas ranking (de vendas): ver_metas_ranking foi encontrada e ativada
		nomes2, _ := contarLeituraDeepSeek(l.reqs[2])
		if !slices.Contains(nomes2, "ver_metas_ranking") {
			t.Fatalf("busca não ativou ferramenta permitida ver_metas_ranking: %v", nomes2)
		}
	})

	t.Run("Anthropic com PerfilIA so vendas nao inclui proibidas nem com defer_loading", func(t *testing.T) {
		var corpo []byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			corpo, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"Certo."}],"usage":{"input_tokens":50,"output_tokens":5}}`))
		}))
		t.Cleanup(srv.Close)
		h := setup(t)
		a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, AI: ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}}, h.db)
		httpSrv := httptest.NewServer(a.Router)
		t.Cleanup(httpSrv.Close)
		h.srv = httpSrv
		c, email := h.empresa("IA Perfil Sob Demanda Anthropic")
		x := p22{h: h, admin: c, tenant: tenantDe(t, h, email)}
		expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"sob_demanda"}}), 200)
		expect(t, c.do("PUT", "/v1/acesso/ia?sujeito_tipo=empresa", map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 0}), 200)
		expect(t, c.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
		x.modo(t, `{"ia":"ativo"}`)

		expect(t, c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}), 200)
		s := string(corpo)
		for _, proibida := range []string{`"listar_contas_a_pagar"`, `"listar_notas_fiscais"`, `"buscar_clientes"`} {
			if strings.Contains(s, proibida) {
				t.Fatalf("Anthropic recebeu ferramenta proibida %s mesmo com PerfilIA só vendas", proibida)
			}
		}
		if !strings.Contains(s, `"listar_vendas"`) || !strings.Contains(s, `"ver_metas_ranking"`) {
			t.Fatalf("Anthropic deveria receber as ferramentas permitidas de vendas (núcleo + adiadas)")
		}
	})
}

// IA-V2-01 + IA-V2-10: mede a bateria de 50 perguntas sobre o catálogo real de ferramentas de leitura do MCP (~495 ferramentas),
// comparando nota e tokens de entrada por pergunta antes e depois de sob_demanda (DeepSeek e Anthropic).
func TestIAV201AvaliacaoAntesDepois(t *testing.T) {
	a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir()}, &db.DB{})
	_, defs := mcpserver.Build(a.MCPDeps)
	extras := assistente.FerramentasDeLeitura(defs)
	if len(extras) < 400 {
		t.Fatalf("esperava o catálogo real de leitura do MCP (400+), vieram %d", len(extras))
	}
	casos := avaliacao.Casos()
	antes := avaliacao.Rodar(context.Background(), avaliacao.Opcoes{
		Provedor: avaliacao.Roteiro{Casos: casos},
		Casos:    casos,
		Extras:   extras,
	})
	deep := avaliacao.Rodar(context.Background(), avaliacao.Opcoes{
		Provedor:   avaliacao.Roteiro{Casos: casos, Provedor: ai.ProvedorDeepSeek},
		Casos:      casos,
		Extras:     extras,
		SobDemanda: true,
	})
	anth := avaliacao.Rodar(context.Background(), avaliacao.Opcoes{
		Provedor:   avaliacao.Roteiro{Casos: casos, Provedor: ai.ProvedorAnthropic},
		Casos:      casos,
		Extras:     extras,
		SobDemanda: true,
	})
	t.Logf("IA-V2-01 medição (%d ferramentas MCP, %d casos): antes=%.1f%% (%d tok/perg) | deepseek sob_demanda=%.1f%% (%d tok/perg) | anthropic sob_demanda=%.1f%% (%d tok/perg)",
		len(extras), len(casos),
		100*antes.Pontuacao(), antes.TokensPorPergunta(),
		100*deep.Pontuacao(), deep.TokensPorPergunta(),
		100*anth.Pontuacao(), anth.TokensPorPergunta(),
	)
	if antes.Pontuacao() != 1 || deep.Pontuacao() < antes.Pontuacao() || anth.Pontuacao() < antes.Pontuacao() {
		t.Fatalf("nota caiu: antes=%.2f deep=%.2f anth=%.2f", antes.Pontuacao(), deep.Pontuacao(), anth.Pontuacao())
	}
	if deep.TokensPorPergunta() >= antes.TokensPorPergunta()/5 || anth.TokensPorPergunta() >= antes.TokensPorPergunta()/5 {
		t.Fatalf("esperava redução >=80%% nos tokens/pergunta: antes=%d deep=%d anth=%d", antes.TokensPorPergunta(), deep.TokensPorPergunta(), anth.TokensPorPergunta())
	}
}
