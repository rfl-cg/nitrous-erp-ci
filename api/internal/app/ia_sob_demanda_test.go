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
	"nitrous/api/internal/iagasto"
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

// IA-V2-01 (achado 2): avalia buscar_ferramentas na DeepSeek sobre o catálogo real (~488 ferramentas de leitura do MCP)
// usando consultas em linguagem natural pt-BR (com e sem acento, nunca o nome exato da ferramenta), conferindo top 8 e
// fechando o laço completo de avaliação (avaliacao.Rodar + Roteiro) para ferramentas fora do núcleo.
func TestIAV201BuscaTextoLivreCatalogoReal(t *testing.T) {
	a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir()}, &db.DB{})
	_, defs := mcpserver.Build(a.MCPDeps)
	extras := assistente.FerramentasDeLeitura(defs)
	if len(extras) < 400 {
		t.Fatalf("esperava catálogo real de leitura do MCP (400+), vieram %d", len(extras))
	}

	t.Run("consultas em texto livre pt-BR (com e sem acento) encontram o alvo no top 8", func(t *testing.T) {
		casos := []struct {
			consulta string
			espera   string
		}{
			{"boleto vencido", "listar_boletos"},
			{"boletos bancários", "listar_boletos"},
			{"comissão do vendedor", "relatorio_comissoes"},
			{"comissao vendedor", "relatorio_comissoes"},
			{"notas fiscais de serviço", "listar_notas_servico"},
			{"nota fiscal servico", "listar_notas_servico"},
			{"fluxo de caixa previsto", "consultar_fluxo_de_caixa"},
			{"giro de estoque parado", "giro_estoque"},
			{"sugestão de reposição de estoque", "sugestao_reposicao"},
			{"sugestao reposicao", "sugestao_reposicao"},
			{"transferência entre lojas", "listar_transferencias"},
			{"transferencia lojas", "listar_transferencias"},
			{"devoluções e trocas", "listar_devolucoes"},
			{"ranking de metas da equipe", "ver_metas_ranking"},
			{"clientes em risco de perder", "clientes_em_risco"},
			{"pontos de fidelidade", "saldo_fidelidade"},
			{"obrigações fiscais simples nacional", "listar_obrigacoes_fiscais"},
			{"obrigacoes fiscais", "listar_obrigacoes_fiscais"},
			{"anúncios mercado livre", "listar_anuncios_canais"},
			{"anuncios shopee", "listar_anuncios_canais"},
			{"dre gerencial lucro", "consultar_dre"},
			{"cupons de desconto", "listar_cupons"},
		}
		busca := assistente.NovaFerramentaBusca(extras)
		for _, c := range casos {
			achou := assistente.BuscarNoCatalogo(extras, c.consulta, "", 8)
			if !slices.ContainsFunc(achou, func(d ai.ToolDef) bool { return d.Name == c.espera }) {
				nomes := make([]string, len(achou))
				for i, d := range achou {
					nomes[i] = d.Name
				}
				t.Errorf("BuscarNoCatalogo(%q) não trouxe %q no top 8; vieram %v", c.consulta, c.espera, nomes)
				continue
			}
			rawArgs, _ := json.Marshal(map[string]string{"consulta": c.consulta})
			out, err := busca.Run(context.Background(), rawArgs)
			if err != nil {
				t.Fatalf("buscar_ferramentas(%q): %v", c.consulta, err)
			}
			rd, ok := out.(ai.ResultadoDescoberta)
			if !ok || !slices.ContainsFunc(rd.Ferramentas, func(d ai.ToolDef) bool { return d.Name == c.espera }) {
				t.Errorf("buscar_ferramentas(%q) não ativou %q", c.consulta, c.espera)
			}
		}
	})

	t.Run("avaliacao DeepSeek descobre ferramentas reais adiadas com texto livre pt-BR", func(t *testing.T) {
		respostas := map[string]any{
			"listar_boletos":            map[string]any{"total": 4, "valor_vencido": "2150.00"},
			"relatorio_comissoes":       map[string]any{"total_comissao": "3420.75"},
			"listar_notas_servico":      map[string]any{"total": 11, "valor": "8900.00"},
			"sugestao_reposicao":        map[string]any{"itens": 9, "custo_estimado": "1240.50"},
			"listar_obrigacoes_fiscais": map[string]any{"obrigacoes": 3, "regime": "Simples Nacional"},
			"consultar_fluxo_de_caixa":  map[string]any{"saldo_previsto": "19850.20"},
		}
		// Mantém nome, descrição, esquema e módulo reais do MCP; troca apenas Run nos alvos sintéticos da avaliação.
		extrasEval := slices.Clone(extras)
		for i := range extrasEval {
			if resp, ok := respostas[extrasEval[i].Name]; ok {
				r := resp
				extrasEval[i].Run = func(context.Context, json.RawMessage) (any, error) { return r, nil }
			}
		}
		casos := []avaliacao.Caso{
			{ID: "tl01", Categoria: "financeiro", Pergunta: "Quantos boletos vencidos temos?", Busca: "boleto vencido", Ferramentas: []string{"listar_boletos"}, Args: `{}`, Numeros: []string{"4", "2150.00"}},
			{ID: "tl02", Categoria: "vendas", Pergunta: "Quanto deu de comissão dos vendedores?", Busca: "comissão do vendedor", Ferramentas: []string{"relatorio_comissoes"}, Args: `{}`, Numeros: []string{"3420.75"}},
			{ID: "tl03", Categoria: "vendas", Pergunta: "Qual o total de comissao dos vendedores?", Busca: "comissao vendedor", Ferramentas: []string{"relatorio_comissoes"}, Args: `{}`, Numeros: []string{"3420.75"}},
			{ID: "tl04", Categoria: "fiscal", Pergunta: "Quantas notas de serviço emitimos?", Busca: "notas fiscais de serviço", Ferramentas: []string{"listar_notas_servico"}, Args: `{}`, Numeros: []string{"11", "8900.00"}},
			{ID: "tl05", Categoria: "estoque", Pergunta: "Qual a sugestao de reposicao do estoque?", Busca: "sugestao reposicao", Ferramentas: []string{"sugestao_reposicao"}, Args: `{}`, Numeros: []string{"9", "1240.50"}},
			{ID: "tl06", Categoria: "fiscal", Pergunta: "Quais obrigações fiscais vencem em breve?", Busca: "obrigações fiscais simples nacional", Ferramentas: []string{"listar_obrigacoes_fiscais"}, Args: `{}`, Numeros: []string{"3"}, Textos: []string{"Simples Nacional"}},
			{ID: "tl07", Categoria: "financeiro", Pergunta: "Qual o saldo previsto no fluxo de caixa?", Busca: "fluxo de caixa previsto", Ferramentas: []string{"consultar_fluxo_de_caixa"}, Args: `{}`, Numeros: []string{"19850.20"}},
		}
		rel := avaliacao.Rodar(context.Background(), avaliacao.Opcoes{
			Provedor:   avaliacao.Roteiro{Casos: casos, Provedor: ai.ProvedorDeepSeek},
			Casos:      casos,
			Extras:     extrasEval,
			SobDemanda: true,
		})
		if rel.Pontuacao() != 1 {
			t.Fatalf("avaliação DeepSeek com texto livre pt-BR deveria fechar 100%%:\n%s", rel.Texto())
		}
		for _, res := range rel.Resultados {
			if len(res.Usadas) < 2 || res.Usadas[0] != assistente.NomeBuscaFerramentas {
				t.Fatalf("caso %s deveria descobrir a ferramenta fora do núcleo via buscar_ferramentas: %v", res.Caso.ID, res.Usadas)
			}
		}
	})
}

type provedorFixoUso struct {
	nome   string
	modelo string
	usage  ai.Usage
}

func (p provedorFixoUso) Name() string         { return p.nome }
func (p provedorFixoUso) DefaultModel() string { return p.modelo }
func (p provedorFixoUso) Chat(_ context.Context, _ ai.Request) (ai.Response, error) {
	return ai.Response{Text: "ok", Model: p.modelo, Usage: p.usage}, nil
}

// IA-V2-01 (achado 5): prova que o razão de gasto (ProvedorComTeto + iagasto.Ledger.Liquidar) reconcilia o custo real
// quando o buscador carrega vários esquemas na rodada e o consumo real ultrapassa a reserva fixa de 1.200 bytes de
// EstimarEntrada — e que o teto bloqueia a chamada seguinte após o acerto.
func TestIAV201RazaoReconciliaEsquemasCarregados(t *testing.T) {
	h := setup(t)

	t.Run("Anthropic com defer_loading reconcilia excesso de tokens reais e bloqueia proxima chamada no teto", func(t *testing.T) {
		ctx, l, tid := ctxIAGasto(t, h, "IAG Reconcilia Defer")
		// Teto de 30.000 micro-USD: a reserva com ferramentas adiadas (+1.200 bytes) cabe com folga, mas o consumo real
		// depois que o buscador nativo carrega vários esquemas (16.000 tokens de entrada) custa 34.000 micro-USD.
		if err := l.SalvarConfig(ctx, iagasto.Config{Ligada: true, TetoMicroUSD: 30_000, ReservaResumoMicroUSD: 0}); err != nil {
			t.Fatal(err)
		}
		var tools []ai.Tool
		for i := 0; i < 8; i++ {
			tools = append(tools, ai.Tool{Name: "core_" + string(rune('a'+i)), Description: "Consulta núcleo.", Schema: json.RawMessage(`{"type":"object"}`)})
		}
		esquemaGrande := json.RawMessage(`{"type":"object","properties":{"filtro":{"type":"string","description":"` + strings.Repeat("x", 1500) + `"}}}`)
		for i := 0; i < 60; i++ {
			tools = append(tools, ai.Tool{Name: "adiada_" + string(rune('a'+i/26)) + string(rune('a'+i%26)), Description: "Consulta adiada.", Schema: esquemaGrande, DeferLoading: true})
		}
		req := ai.Request{System: "Assistente.", Messages: []ai.Message{{Role: ai.User, Content: "oi"}}, Tools: tools, MaxTokens: 500}
		estTokens := assistente.EstimarEntrada(req)
		if estTokens >= 5_000 {
			t.Fatalf("esperava estimativa compacta com defer_loading (folga de 1200 bytes), veio %d tokens", estTokens)
		}

		// claude-sonnet-5-5: US$ 2/Mtok entrada, US$ 10/Mtok saída -> 16.000*2 + 200*10 = 34.000 micro-USD.
		prov := assistente.ProvedorComTeto(
			provedorFixoUso{nome: ai.ProvedorAnthropic, modelo: "claude-sonnet-5-5", usage: ai.Usage{InputTokens: 16_000, OutputTokens: 200}},
			l, iagasto.OrigemAssistente,
		)
		if _, err := prov.Chat(ctx, req); err != nil {
			t.Fatalf("1ª chamada deveria caber na reserva inicial e liquidar o real: %v", err)
		}

		u, err := l.Uso(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if u.GastoMicroUSD != 34_000 || u.EntradaTokens != 16_000 || u.RestaMicroUSD != 0 {
			t.Fatalf("razão não reconciliou o consumo real após carregar esquemas: %+v", u)
		}
		var estado string
		var custo int64
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado, custo_microusd FROM ia_gastos WHERE tenant_id = $1`, tid).Scan(&estado, &custo); err != nil {
			t.Fatal(err)
		}
		if estado != "liquidado" || custo != 34_000 {
			t.Fatalf("registro em ia_gastos inesperado: estado=%q custo=%d", estado, custo)
		}

		// Como o acerto reconciliado superou o teto de 30.000, a próxima chamada é barrada imediatamente com teto_ia.
		if _, err := prov.Chat(ctx, req); codigoErroIA(err) != iagasto.CodigoTeto {
			t.Fatalf("próxima chamada deveria ser bloqueada com teto_ia após reconciliação, veio %v", err)
		}
	})

	t.Run("DeepSeek na 2a rodada estima os esquemas carregados e liquida cada rodada no razao", func(t *testing.T) {
		ctx, l, _ := ctxIAGasto(t, h, "IAG Reconcilia DeepSeek")
		if err := l.SalvarConfig(ctx, iagasto.Config{Ligada: true, TetoMicroUSD: 1_000_000, ReservaResumoMicroUSD: 0}); err != nil {
			t.Fatal(err)
		}
		esquemaGrande := json.RawMessage(`{"type":"object","properties":{"q":{"type":"string","description":"` + strings.Repeat("y", 1800) + `"}}}`)
		req1 := ai.Request{
			System:    "Assistente.",
			Messages:  []ai.Message{{Role: ai.User, Content: "buscar"}},
			Tools:     []ai.Tool{{Name: assistente.NomeBuscaFerramentas, Description: "Busca.", Schema: json.RawMessage(`{"type":"object"}`)}},
			MaxTokens: 500,
		}
		req2 := req1
		for i := 0; i < 8; i++ {
			req2.Tools = append(req2.Tools, ai.Tool{Name: "descoberta_" + string(rune('a'+i)), Description: "Ferramenta descoberta.", Schema: esquemaGrande})
		}
		if est1, est2 := assistente.EstimarEntrada(req1), assistente.EstimarEntrada(req2); est2 <= est1+4_000 {
			t.Fatalf("2ª rodada com 8 esquemas descobertos deveria crescer a reserva: est1=%d est2=%d", est1, est2)
		}

		p1 := assistente.ProvedorComTeto(
			provedorFixoUso{nome: ai.ProvedorDeepSeek, modelo: "claude-sonnet-5-5", usage: ai.Usage{InputTokens: 1_000, OutputTokens: 100}},
			l, iagasto.OrigemAssistente,
		)
		p2 := assistente.ProvedorComTeto(
			provedorFixoUso{nome: ai.ProvedorDeepSeek, modelo: "claude-sonnet-5-5", usage: ai.Usage{InputTokens: 9_000, OutputTokens: 150}},
			l, iagasto.OrigemAssistente,
		)
		if _, err := p1.Chat(ctx, req1); err != nil {
			t.Fatal(err)
		}
		if _, err := p2.Chat(ctx, req2); err != nil {
			t.Fatal(err)
		}
		u, err := l.Uso(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// (1.000*2 + 100*10) + (9.000*2 + 150*10) = 3.000 + 19.500 = 22.500 micro-USD; entrada = 10.000 tokens.
		if u.GastoMicroUSD != 22_500 || u.EntradaTokens != 10_000 {
			t.Fatalf("uso reconciliado das 2 rodadas errado: %+v", u)
		}
	})
}
