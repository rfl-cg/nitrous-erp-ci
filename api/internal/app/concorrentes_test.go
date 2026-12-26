package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/config"
)

// LX-09: monitor de preços dos concorrentes. A IA é sempre falsa (um servidor de teste no formato OpenAI): nenhum teste chama IA de verdade.

var pngMinimo = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

type iaMonitorFalsa struct {
	srv       *httptest.Server
	chamadas  atomic.Int32
	ultimo    atomic.Value // corpo da última requisição
	resposta  atomic.Value // texto que o "modelo" devolve
	tokensIn  int
	tokensOut int
	porta     chan struct{} // se houver, a resposta espera ela abrir (para provar leituras simultâneas)
}

func novaIAMonitor(t *testing.T, resposta string) *iaMonitorFalsa {
	f := &iaMonitorFalsa{tokensIn: 1000, tokensOut: 200}
	f.resposta.Store(resposta)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.chamadas.Add(1)
		if f.porta != nil {
			<-f.porta
		}
		b, _ := io.ReadAll(r.Body)
		f.ultimo.Store(string(b))
		out, _ := json.Marshal(f.resposta.Load().(string))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"model":"modelo-falso","choices":[{"message":{"content":%s}}],"usage":{"prompt_tokens":%d,"completion_tokens":%d}}`, out, f.tokensIn, f.tokensOut)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

const encarteJSON = "```json\n" + `{"produtos":[
 {"lido":"DETERG. LIQ 500ML","nome":"Detergente líquido 500 ml","preco":1.99,"unidade":"un","qtd":1},
 {"lido":"DESINF. 2L","nome":"Desinfetante 2 L","preco":"7,49","unidade":"un","qtd":1},
 {"lido":"CAFE 500G L3","nome":"Café 500 g","preco":31.80,"unidade":"un","qtd":3},
 {"lido":"SEM PRECO","nome":"Brinde","preco":null}]}` + "\n```"

func setupConcorrentes(t *testing.T, ia *iaMonitorFalsa, mod func(*config.Config)) *harness {
	return setupCfg(t, func(c *config.Config) {
		if ia != nil {
			c.AI = ai.Config{Default: "openai", OpenAIKey: "k", OpenAIBaseURL: ia.srv.URL + "/v1", MonitorProvedor: "openai"}
		}
		if mod != nil {
			mod(c)
		}
	})
}

func empresaConc(t *testing.T, c *client, nome string) string {
	t.Helper()
	r := c.do("POST", "/v1/precos-concorrentes/empresas", map[string]any{"nome": nome})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func envioManual(t *testing.T, c *client, emp, de string, linhas ...map[string]any) map[string]any {
	t.Helper()
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "manual", "valido_de": de})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = c.do("POST", "/v1/precos-concorrentes/envios/"+id+"/gravar", map[string]any{"linhas": linhas})
	expect(t, r, 200)
	return r.M()
}

func linhaConc(nome string, centavos int, item string) map[string]any {
	l := map[string]any{"nome": nome, "preco_centavos": centavos, "qtd": 1, "unidade": "un"}
	if item != "" {
		l["item_id"] = item
	}
	return l
}

func itemConc(t *testing.T, c *client, b base, nome, preco string) string {
	t.Helper()
	r := c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"precos": []map[string]any{{"tabela_id": b.tabela, "valor": preco}}}))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// O fluxo inteiro: envio, páginas, leitura pela IA, conferência (corrige, tira uma linha), gravação, ranking e ligação.
func TestConcorrentesLeituraConferenciaEGravacao(t *testing.T) {
	ia := novaIAMonitor(t, encarteJSON)
	h := setupConcorrentes(t, ia, nil)
	c, _ := h.empresa("Mercado Monitor")
	b := carregarBase(t, c)
	detergente := itemConc(t, c, b, "Detergente líquido 500 ml", "2,49")
	emp := empresaConc(t, c, "Atacadão Exemplo")
	expect(t, c.do("POST", "/v1/precos-concorrentes/empresas", map[string]any{"nome": "atacadão exemplo"}), 409)

	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "foto", "valido_de": "2026-11-26", "valido_ate": "2026-11-30"})
	expect(t, r, 201)
	envio := r.M()["id"].(string)
	// ler sem página recusa; texto que não é imagem nem PDF recusa
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+envio+"/ler", nil), 422)
	expect(t, c.upload("/v1/precos-concorrentes/envios/"+envio+"/paginas", "x.txt", []byte("não sou imagem")), 422)
	r = c.upload("/v1/precos-concorrentes/envios/"+envio+"/paginas", "pagina1.png", pngMinimo)
	expect(t, r, 201)
	if r.M()["paginas"].(float64) != 1 {
		t.Fatalf("páginas: %s", r.Body)
	}
	pg := c.do("GET", "/v1/precos-concorrentes/envios/"+envio+"/paginas/1", nil)
	expect(t, pg, 200)
	// Cabeçalhos da página baixada: iguais aos de antes da resposta compartilhada (DUP-46).
	if pg.Header.Get("Cache-Control") != "private, no-store" || pg.Header.Get("Referrer-Policy") != "no-referrer" ||
		pg.Header.Get("X-Content-Type-Options") != "nosniff" || pg.Header.Get("Content-Security-Policy") != "default-src 'none'; img-src 'self' data:; sandbox" ||
		!strings.HasPrefix(pg.Header.Get("Content-Disposition"), "inline;") && !strings.HasPrefix(pg.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("cabeçalhos da página: %v", pg.Header)
	}

	r = c.do("POST", "/v1/precos-concorrentes/envios/"+envio+"/ler", nil)
	expect(t, r, 200)
	lido := r.M()
	linhas := lido["linhas"].([]any)
	if lido["status"] != "lido" || len(linhas) != 3 || lido["custo_microusd"].(float64) <= 0 {
		t.Fatalf("leitura: %s", r.Body)
	}
	// a imagem foi na requisição à IA (leitura por visão), com o prompt e sem dado de cliente
	if u := ia.ultimo.Load().(string); !strings.Contains(u, "image_url") || !strings.Contains(u, "data:image/png;base64,") || !strings.Contains(u, "Atacadão Exemplo") {
		t.Fatalf("requisição à IA sem a imagem: %.300s", u)
	}
	l0 := linhas[0].(map[string]any)
	if l0["item_id"] != detergente || l0["ligacao"] != "sugerida" || l0["preco_centavos"].(float64) != 199 {
		t.Fatalf("sugestão de item: %v", l0)
	}
	if cafe := linhas[2].(map[string]any); cafe["qtd"].(float64) != 3 || cafe["preco_centavos"].(float64) != 3180 || cafe["item_id"] != nil {
		t.Fatalf("combo: %v", cafe)
	}
	// nada virou preço antes da conferência
	var cmp struct{ Total int }
	c.do("GET", "/v1/precos-concorrentes/itens", nil).JSON(&cmp)
	if cmp.Total != 0 {
		t.Fatalf("preço gravado antes da conferência: %d", cmp.Total)
	}

	// conferência: corrige o preço do desinfetante, tira o café (não vai na lista) e grava
	l1 := linhas[1].(map[string]any)
	l1["preco_centavos"] = 759
	r = c.do("POST", "/v1/precos-concorrentes/envios/"+envio+"/gravar", map[string]any{"linhas": []any{l0, l1}})
	expect(t, r, 200)
	g := r.M()
	if g["status"] != "gravado" || g["linhas_lidas"].(float64) != 3 || g["linhas_gravadas"].(float64) != 2 || len(g["linhas"].([]any)) != 0 {
		t.Fatalf("gravação: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+envio+"/gravar", map[string]any{"linhas": []any{l0}}), 409)
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+envio+"/ler", nil), 409)

	var rk struct {
		Item          string
		Nosso         int64 `json:"nosso_preco_centavos"`
		DiferencaBP   int   `json:"diferenca_bp"`
		Top3, Ultimos []map[string]any
		Historico     []map[string]any
	}
	c.do("GET", "/v1/precos-concorrentes/itens/"+detergente, nil).JSON(&rk)
	if rk.Nosso != 249 || len(rk.Top3) != 1 || rk.Top3[0]["empresa"] != "Atacadão Exemplo" || rk.Top3[0]["preco_centavos"].(float64) != 199 || rk.Top3[0]["observado_em"] != "2026-11-26" || rk.DiferencaBP != 2512 {
		t.Fatalf("ranking: %+v", rk)
	}
	// o produto sem item aparece na lista «sem ligação» e se liga depois; a ligação é lembrada na próxima leitura
	var sem struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/precos-concorrentes/sem-ligacao", nil).JSON(&sem)
	if sem.Total != 1 || sem.Items[0]["nome"] != "Desinfetante 2 L" {
		t.Fatalf("sem ligação: %+v", sem)
	}
	desinf := itemConc(t, c, b, "Desinfetante frag. 2 L", "8,90")
	expect(t, c.do("PUT", "/v1/precos-concorrentes/produtos/"+sem.Items[0]["id"].(string)+"/item", map[string]any{"item_id": desinf}), 204)
	r = c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "x"})
	expect(t, r, 201)
	r = c.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/ler", nil)
	expect(t, r, 200)
	if l := r.M()["linhas"].([]any)[1].(map[string]any); l["item_id"] != desinf || l["ligacao"] != "lembrada" {
		t.Fatalf("ligação lembrada: %v", l)
	}
	// comparação por item e filtro «só onde estamos mais caros»
	c.do("GET", "/v1/precos-concorrentes/itens?mais_caros=true", nil).JSON(&cmp)
	if cmp.Total != 2 {
		t.Fatalf("comparados: %d", cmp.Total)
	}
	// descartar encerra sem gravar
	r = c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "x"})
	id2 := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+id2+"/descartar", nil), 200)
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+id2+"/descartar", nil), 409)
	var lista struct {
		Total          int
		EnviosMes      int `json:"envios_mes"`
		PrecosMes      int `json:"precos_mes"`
		DescartadosMes int `json:"descartados_mes"`
	}
	c.do("GET", "/v1/precos-concorrentes/envios", nil).JSON(&lista)
	if lista.Total != 3 || lista.PrecosMes != 2 || lista.DescartadosMes != 1 {
		t.Fatalf("lista de envios: %+v", lista)
	}
}

// Teto diário de gasto de IA por empresa: no teto a leitura recusa com mensagem clara e a IA nem é chamada; lançar à mão continua.
func TestConcorrentesTetoDiarioDeIA(t *testing.T) {
	ia := novaIAMonitor(t, encarteJSON)
	h := setupConcorrentes(t, ia, nil)
	c, _ := h.empresa("Mercado Teto")
	emp := empresaConc(t, c, "Concorrente Teto")
	var g struct {
		Teto     int64 `json:"teto_diario_microusd"`
		Hoje     int64 `json:"hoje_microusd"`
		Atingido bool  `json:"teto_atingido"`
		Leitura  bool  `json:"leitura_ia"`
	}
	c.do("GET", "/v1/precos-concorrentes/gasto", nil).JSON(&g)
	if g.Teto != 1_000_000 || g.Atingido || !g.Leitura {
		t.Fatalf("padrão do teto: %+v", g)
	}
	expect(t, c.do("PUT", "/v1/precos-concorrentes/gasto/teto", map[string]any{"teto_diario_microusd": -1}), 422)
	// 1000 tokens de entrada e 200 de saída (OpenAI) custam 650 µUSD, mas a leitura reserva o pior caso (~12.206 µUSD: 6.000 tokens de
	// saída) antes de chamar a IA e acerta o custo real depois. Com teto de 13.000, a 3ª leitura (1.300 + 12.206) já não cabe.
	expect(t, c.do("PUT", "/v1/precos-concorrentes/gasto/teto", map[string]any{"teto_diario_microusd": 13000}), 200)
	ler := func() resp {
		r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "Detergente 1,99"})
		expect(t, r, 201)
		return c.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/ler", nil)
	}
	expect(t, ler(), 200) // 0 + 12.206 cabe; o custo real fica em 650
	expect(t, ler(), 200) // 650 + 12.206 = 12.856 ainda cabe
	antes := ia.chamadas.Load()
	r := ler()
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "teto") || !strings.Contains(string(r.Body), "amanhã") || ia.chamadas.Load() != antes {
		t.Fatalf("teto atingido deveria recusar sem chamar a IA: %s", r.Body)
	}
	c.do("GET", "/v1/precos-concorrentes/gasto", nil).JSON(&g)
	if g.Hoje != 1300 { // teto_atingido só acende quando o gasto passa do teto; a recusa vem da reserva do pior caso
		t.Fatalf("gasto do dia: %+v", g)
	}
	// o teto vale por empresa: outra empresa não é afetada
	o, _ := h.empresa("Mercado Sem Teto")
	oe := empresaConc(t, o, "Outro")
	r = o.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": oe, "tipo": "texto", "texto": "Detergente 1,99"})
	expect(t, o.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/ler", nil), 200)
	// subir o teto libera; lançar à mão nunca depende dele
	expect(t, c.do("PUT", "/v1/precos-concorrentes/gasto/teto", map[string]any{"teto_diario_microusd": 5_000_000}), 200)
	expect(t, ler(), 200)
	expect(t, c.do("PUT", "/v1/precos-concorrentes/gasto/teto", map[string]any{"teto_diario_microusd": 0}), 200)
	expect(t, ler(), 409)
	envioManual(t, c, emp, "2026-11-20", linhaConc("Detergente manual", 250, ""))
}

// Resposta que o sistema não consegue ler: o custo já gasto fica registrado e o envio volta para nova tentativa.
func TestConcorrentesRespostaIlegivelCobraOCusto(t *testing.T) {
	ia := novaIAMonitor(t, "Desculpe, não consegui ler este encarte.")
	h := setupConcorrentes(t, ia, nil)
	c, _ := h.empresa("Mercado Ilegivel")
	emp := empresaConc(t, c, "Concorrente")
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "algo"})
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+id+"/ler", nil), 409)
	var e struct {
		Status string
		Custo  int64  `json:"custo_microusd"`
		Aviso  string `json:"aviso"`
	}
	c.do("GET", "/v1/precos-concorrentes/envios/"+id, nil).JSON(&e)
	if e.Status != "rascunho" || e.Custo != 650 || e.Aviso == "" {
		t.Fatalf("envio depois da falha: %+v", e)
	}
	ia.resposta.Store(encarteJSON)
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+id+"/ler", nil), 200)
}

// DeepSeek sem modelo de visão lê só texto: imagem recusa com a mensagem do estado «IA sem leitura de imagem», sem chamar a IA.
func TestConcorrentesIASemVisao(t *testing.T) {
	ia := novaIAMonitor(t, encarteJSON)
	h := setupCfg(t, func(c *config.Config) {
		c.AI = ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekBaseURL: ia.srv.URL + "/v1"}
	})
	c, _ := h.empresa("Mercado Sem Visao")
	emp := empresaConc(t, c, "Concorrente")
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "foto"})
	id := r.M()["id"].(string)
	expect(t, c.upload("/v1/precos-concorrentes/envios/"+id+"/paginas", "p.png", pngMinimo), 201)
	r = c.do("POST", "/v1/precos-concorrentes/envios/"+id+"/ler", nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não lê imagem") || !strings.Contains(string(r.Body), "texto") || ia.chamadas.Load() != 0 {
		t.Fatalf("sem visão: %s", r.Body)
	}
	// texto colado funciona com o mesmo provedor
	r = c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "Detergente 1,99"})
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/ler", nil), 200)
	if u := ia.ultimo.Load().(string); strings.Contains(u, "image_url") {
		t.Fatalf("texto não leva imagem: %.200s", u)
	}
	// com a visão ligada na configuração, a imagem segue
	h2 := setupCfg(t, func(c *config.Config) {
		c.AI = ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekBaseURL: ia.srv.URL + "/v1", DeepSeekVisao: true}
	})
	c2, _ := h2.empresa("Mercado Com Visao")
	e2 := empresaConc(t, c2, "Concorrente")
	r = c2.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": e2, "tipo": "print"})
	id = r.M()["id"].(string)
	expect(t, c2.upload("/v1/precos-concorrentes/envios/"+id+"/paginas", "p.png", pngMinimo), 201)
	expect(t, c2.do("POST", "/v1/precos-concorrentes/envios/"+id+"/ler", nil), 200)
	// sem nenhuma IA configurada a leitura fica indisponível (lançar à mão continua)
	h3 := setup(t)
	c3, _ := h3.empresa("Mercado Sem IA")
	e3 := empresaConc(t, c3, "Concorrente")
	r = c3.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": e3, "tipo": "texto", "texto": "x"})
	expect(t, c3.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/ler", nil), 409)
	var g struct {
		Leitura bool `json:"leitura_ia"`
	}
	c3.do("GET", "/v1/precos-concorrentes/gasto", nil).JSON(&g)
	if g.Leitura {
		t.Fatal("sem IA configurada, leitura_ia deveria ser falso")
	}
}

// Último preço de cada concorrente e top-3 por item; encarte vencido continua na lista, marcado.
func TestConcorrentesTop3EUltimoPrecoPorEmpresa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Ranking")
	b := carregarBase(t, c)
	item := itemConc(t, c, b, "Detergente neutro 500 ml", "2,49")
	a, bb, cc, d := empresaConc(t, c, "Atacadão A"), empresaConc(t, c, "Rede B"), empresaConc(t, c, "Popular C"), empresaConc(t, c, "Caro D")
	envioManual(t, c, a, "2026-11-10", linhaConc("Detergente 500ml", 215, item))
	envioManual(t, c, a, "2026-11-26", linhaConc("Detergente 500ml", 199, item)) // o último da A
	envioManual(t, c, bb, "2026-11-20", linhaConc("Det. neutro", 219, item))
	envioManual(t, c, cc, "2026-11-18", linhaConc("Detergente", 229, item))
	envioManual(t, c, d, "2026-11-01", linhaConc("Detergente D", 399, item))
	// a A subiu o preço depois: o último dela vale, mesmo mais caro que o anterior
	envioManual(t, c, a, "2026-11-28", linhaConc("Detergente 500ml", 249, item))

	var rk struct {
		Top3, Ultimos []map[string]any
		Historico     []map[string]any
		Diferenca     *int `json:"diferenca_bp"`
	}
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if len(rk.Ultimos) != 4 || len(rk.Top3) != 3 {
		t.Fatalf("ranking: %+v", rk)
	}
	nomes := []string{}
	for _, x := range rk.Top3 {
		nomes = append(nomes, x["empresa"].(string))
	}
	if strings.Join(nomes, "|") != "Rede B|Popular C|Atacadão A" || rk.Top3[2]["preco_centavos"].(float64) != 249 {
		t.Fatalf("top-3 deveria ser Rede B, Popular C e Atacadão A (último preço 2,49): %v", nomes)
	}
	if len(rk.Historico) != 6 || rk.Historico[0]["observado_em"] != "2026-11-28" {
		t.Fatalf("histórico: %v", rk.Historico)
	}
	// o encarte venceu e continua no ranking, marcado
	envioVenc := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": bb, "tipo": "manual", "valido_de": "2026-10-01", "valido_ate": "2026-10-05"})
	expect(t, envioVenc, 201)
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+envioVenc.M()["id"].(string)+"/gravar", map[string]any{"linhas": []any{linhaConc("Det. neutro", 150, item)}}), 200)
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk) // o de novembro (mais novo) ainda é o último da B
	if rk.Top3[0]["empresa"] != "Rede B" || rk.Top3[0]["preco_centavos"].(float64) != 219 || rk.Top3[0]["vencido"] != false {
		t.Fatalf("o último preço da B deveria ser o de novembro: %v", rk.Top3[0])
	}
	// concorrente desligado sai do ranking
	expect(t, c.do("PUT", "/v1/precos-concorrentes/empresas/"+bb, map[string]any{"nome": "Rede B", "ativo": false}), 200)
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if len(rk.Ultimos) != 3 || rk.Top3[0]["empresa"] != "Popular C" {
		t.Fatalf("depois de desligar a B: %+v", rk.Top3)
	}
	// o combo divide o preço pela quantidade
	l := linhaConc("Detergente combo", 600, item)
	l["qtd"] = 3
	envioManual(t, c, cc, "2026-11-29", l)
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if rk.Top3[0]["empresa"] != "Popular C" || rk.Top3[0]["preco_centavos"].(float64) != 200 {
		t.Fatalf("combo de 3 por 6,00 deveria valer 2,00 a unidade: %v", rk.Top3[0])
	}
}

// ROB-148: no último dia da validade o preço ainda está valendo; no dia seguinte aparece como vencido.
func TestConcorrentesValidadeNoUltimoDia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Validade")
	b := carregarBase(t, c)
	emp := empresaConc(t, c, "Concorrente Validade")
	base := relogioFixo(t)
	hoje, ontem := diaApos(base, 0), diaApos(base, -1)
	for _, caso := range []struct {
		ate     string
		vencido bool
	}{{hoje, false}, {ontem, true}} {
		item := itemConc(t, c, b, "Sabão em pó "+caso.ate, "9,90")
		r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "manual", "valido_de": caso.ate, "valido_ate": caso.ate})
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/gravar", map[string]any{"linhas": []any{linhaConc("Sabão "+caso.ate, 790, item)}}), 200)
		var rk struct{ Ultimos []map[string]any }
		c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
		if len(rk.Ultimos) != 1 || rk.Ultimos[0]["vencido"] != caso.vencido {
			t.Fatalf("ranking com validade %s: %v", caso.ate, rk.Ultimos)
		}
		var cmp struct{ Items []map[string]any }
		c.do("GET", "/v1/precos-concorrentes/itens?busca="+caso.ate, nil).JSON(&cmp)
		if len(cmp.Items) != 1 || cmp.Items[0]["vencido"] != caso.vencido {
			t.Fatalf("comparados com validade %s: %v", caso.ate, cmp.Items)
		}
	}
}

// Quem só vê não grava; quem não tem nada não entra; o item e a empresa de outra empresa não passam.
func TestConcorrentesPermissoesEConferencia(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Mercado Perm Conc")
	b := carregarBase(t, admin)
	item := itemConc(t, admin, b, "Detergente", "2,49")
	emp := empresaConc(t, admin, "Concorrente")
	verTudo, _ := usuarioNoGrupo(t, h, admin, "Só vê preços", []string{"precos.concorrentes.ver"})
	expect(t, verTudo.do("GET", "/v1/precos-concorrentes/envios", nil), 200)
	expect(t, verTudo.do("GET", "/v1/precos-concorrentes/gasto", nil), 200)
	expect(t, verTudo.do("POST", "/v1/precos-concorrentes/empresas", map[string]any{"nome": "X"}), 403)
	expect(t, verTudo.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "manual"}), 403)
	expect(t, verTudo.do("PUT", "/v1/precos-concorrentes/gasto/teto", map[string]any{"teto_diario_microusd": 1}), 403)
	nada, _ := usuarioNoGrupo(t, h, admin, "Sem nada conc", []string{})
	expect(t, nada.do("GET", "/v1/precos-concorrentes/envios", nil), 403)
	expect(t, nada.do("GET", "/v1/precos-concorrentes/itens/"+item, nil), 403)
	// quem cria mas não tem a config não mexe no teto
	criador, _ := usuarioNoGrupo(t, h, admin, "Cria preços", []string{"precos.concorrentes.ver", "precos.concorrentes.criar", "itens.produtos.ver"})
	expect(t, criador.do("PUT", "/v1/precos-concorrentes/gasto/teto", map[string]any{"teto_diario_microusd": 1}), 403)
	expect(t, criador.do("POST", "/v1/precos-concorrentes/empresas", map[string]any{"nome": "Criada por ele"}), 201)
	// custo e margem só com a permissão de custos
	envioManual(t, admin, emp, "2026-11-26", linhaConc("Detergente", 199, item))
	var rk map[string]any
	criador.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if rk["custo_centavos"] != nil || rk["margem_bp"] != nil {
		t.Fatalf("custo vazou para quem não vê custos: %v", rk)
	}
	admin.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if rk["custo_centavos"] == nil || rk["margem_bp"] == nil {
		t.Fatalf("o administrador deveria ver custo e margem: %v", rk)
	}
	// itens e empresas de fora da empresa são recusados
	outra, _ := h.empresa("Mercado Outra Conc")
	ob := carregarBase(t, outra)
	itemFora := itemConc(t, outra, ob, "Item de fora", "1,00")
	r := admin.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "manual"})
	id := r.M()["id"].(string)
	expect(t, admin.do("POST", "/v1/precos-concorrentes/envios/"+id+"/gravar", map[string]any{"linhas": []any{linhaConc("X", 100, itemFora)}}), 422)
	expect(t, admin.do("POST", "/v1/precos-concorrentes/envios/"+id+"/gravar", map[string]any{"linhas": []any{}}), 422)
	expect(t, admin.do("POST", "/v1/precos-concorrentes/envios/"+id+"/gravar", map[string]any{"linhas": []any{linhaConc("X", 0, "")}}), 422)
	expect(t, admin.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": "00000000-0000-0000-0000-000000000001", "tipo": "manual"}), 422)
	expect(t, admin.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "manual", "valido_de": "2026-11-30", "valido_ate": "2026-11-01"}), 422)
	// excluir um envio apaga os preços dele
	g := envioManual(t, admin, emp, "2026-11-27", linhaConc("Detergente", 120, item))
	expect(t, verTudo.do("DELETE", "/v1/precos-concorrentes/envios/"+g["id"].(string), nil), 403)
	expect(t, admin.do("DELETE", "/v1/precos-concorrentes/envios/"+g["id"].(string), nil), 204)
	expect(t, admin.do("GET", "/v1/precos-concorrentes/envios/"+g["id"].(string), nil), 404)
	var cmp struct {
		Items []map[string]any
	}
	admin.do("GET", "/v1/precos-concorrentes/itens", nil).JSON(&cmp)
	if len(cmp.Items) != 1 || cmp.Items[0]["menor_centavos"].(float64) != 199 {
		t.Fatalf("depois de excluir o envio mais barato: %v", cmp.Items)
	}
}

func TestIsolamentoConcorrentes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Conc Isolamento A")
	bb, _ := h.empresa("Conc Isolamento B")
	ba := carregarBase(t, a)
	itemA := itemConc(t, a, ba, "Detergente A", "2,49")
	empA := empresaConc(t, a, "Concorrente da A")
	env := envioManual(t, a, empA, "2026-11-26", linhaConc("Detergente", 199, itemA))
	envA := env["id"].(string)
	expect(t, a.upload("/v1/precos-concorrentes/envios/"+envA+"/paginas", "p.png", pngMinimo), 409) // manual não recebe página

	var emps []map[string]any
	bb.do("GET", "/v1/precos-concorrentes/empresas", nil).JSON(&emps)
	var lista struct{ Items []map[string]any }
	bb.do("GET", "/v1/precos-concorrentes/envios", nil).JSON(&lista)
	var cmp struct{ Items []map[string]any }
	bb.do("GET", "/v1/precos-concorrentes/itens", nil).JSON(&cmp)
	var sem struct{ Items []map[string]any }
	bb.do("GET", "/v1/precos-concorrentes/sem-ligacao", nil).JSON(&sem)
	if len(emps) != 0 || len(lista.Items) != 0 || len(cmp.Items) != 0 || len(sem.Items) != 0 {
		t.Fatalf("B viu dados da A: %v %v %v %v", emps, lista.Items, cmp.Items, sem.Items)
	}
	expect(t, bb.do("GET", "/v1/precos-concorrentes/envios/"+envA, nil), 404)
	expect(t, bb.do("GET", "/v1/precos-concorrentes/itens/"+itemA, nil), 404)
	expect(t, bb.do("DELETE", "/v1/precos-concorrentes/envios/"+envA, nil), 404)
	expect(t, bb.do("POST", "/v1/precos-concorrentes/envios/"+envA+"/descartar", nil), 404)
	expect(t, bb.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": empA, "tipo": "manual"}), 422)
	var g struct {
		Mes int64 `json:"mes_microusd"`
	}
	bb.do("GET", "/v1/precos-concorrentes/gasto", nil).JSON(&g)

	// FK composta: nada de B aponta para registro de A
	var tenantB, empresaDaA, itemDaA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Conc Isolamento B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM monitor_empresas WHERE nome = 'Concorrente da A'`).Scan(&empresaDaA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM itens WHERE nome = 'Detergente A'`).Scan(&itemDaA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO monitor_envios (tenant_id, empresa_id, tipo) VALUES ($1, $2, 'manual')`, tenantB, empresaDaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar concorrente de outra empresa: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO monitor_produtos (tenant_id, empresa_id, nome, nome_norm, item_id) VALUES ($1, $2, 'x', 'x', $3)`, tenantB, empresaDaA, itemDaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar produto de outra empresa: %v", err)
	}
}

// O MCP lê o monitor com mcp:read e só grava com mcp:write (e a permissão de criar de quem fez a chave).
func TestConcorrentesMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado MCP Conc")
	b := carregarBase(t, c)
	item := itemConc(t, c, b, "Detergente MCP", "2,49")
	emp := empresaConc(t, c, "Concorrente MCP")
	envioManual(t, c, emp, "2026-11-26", linhaConc("Detergente", 199, item))

	leitura := h.sessaoMCP(t, c)
	res, err := leitura.CallTool(context.Background(), &mcp.CallToolParams{Name: "ranking_preco_item", Arguments: map[string]any{"item_id": item}})
	if err != nil || res.IsError {
		t.Fatalf("ranking pelo MCP: %v %+v", err, res)
	}
	if txt, _ := json.Marshal(res.StructuredContent); !strings.Contains(string(txt), "Concorrente MCP") || strings.Contains(string(txt), "custo_centavos") {
		t.Fatalf("ranking pelo MCP: %s", txt)
	}
	res, _ = leitura.CallTool(context.Background(), &mcp.CallToolParams{Name: "comparar_precos_concorrentes", Arguments: map[string]any{"mais_caros": true}})
	if res == nil || res.IsError {
		t.Fatalf("comparação pelo MCP: %+v", res)
	}
	if res, err = leitura.CallTool(context.Background(), &mcp.CallToolParams{Name: "registrar_precos_concorrente", Arguments: map[string]any{"empresa_id": emp, "linhas": []any{map[string]any{"nome": "X", "preco_centavos": 100}}}}); err == nil && !res.IsError {
		t.Fatal("chave só de leitura gravou preço")
	}
	escrita := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err = escrita.CallTool(context.Background(), &mcp.CallToolParams{Name: "registrar_precos_concorrente", Arguments: map[string]any{"empresa_id": emp, "valido_de": "2026-11-28",
		"linhas": []any{map[string]any{"nome": "Detergente", "preco_centavos": 175, "item_id": item}}}})
	if err != nil || res.IsError {
		t.Fatalf("registrar pelo MCP: %v %+v", err, res)
	}
	var rk struct {
		Top3 []map[string]any
	}
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if rk.Top3[0]["preco_centavos"].(float64) != 175 {
		t.Fatalf("o preço do MCP deveria ser o último: %v", rk.Top3)
	}
}

// Duas leituras ao mesmo tempo perto do teto: a primeira reserva o pior caso antes de chamar a IA, a segunda enxerga a reserva e recusa.
func TestConcorrentesTetoComLeiturasSimultaneas(t *testing.T) {
	ia := novaIAMonitor(t, encarteJSON)
	ia.porta = make(chan struct{})
	h := setupConcorrentes(t, ia, nil)
	c, _ := h.empresa("Mercado Simultaneo")
	emp := empresaConc(t, c, "Concorrente Simultaneo")
	// cabe uma reserva (~12.206 µUSD), não duas
	expect(t, c.do("PUT", "/v1/precos-concorrentes/gasto/teto", map[string]any{"teto_diario_microusd": 20000}), 200)
	envio := func() string {
		r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "Detergente 1,99"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	a, b := envio(), envio()
	res := make(chan int, 2)
	for _, id := range []string{a, b} {
		go func() { res <- c.do("POST", "/v1/precos-concorrentes/envios/"+id+"/ler", nil).Status }()
	}
	// quem perdeu volta logo (409, sem chamar a IA); quem ganhou fica preso na porta da IA falsa
	if st := <-res; st != 409 {
		t.Fatalf("a leitura que perdeu a corrida deveria recusar com 409, veio %d", st)
	}
	var g struct {
		Hoje int64 `json:"hoje_microusd"`
	}
	c.do("GET", "/v1/precos-concorrentes/gasto", nil).JSON(&g)
	if g.Hoje < 10000 {
		t.Fatalf("a leitura em andamento deveria estar reservada no gasto do dia: %d", g.Hoje)
	}
	close(ia.porta)
	if st := <-res; st != 200 {
		t.Fatalf("a leitura que ganhou deveria passar: %d", st)
	}
	if n := ia.chamadas.Load(); n != 1 {
		t.Fatalf("só uma leitura deveria chegar à IA, chegaram %d", n)
	}
	c.do("GET", "/v1/precos-concorrentes/gasto", nil).JSON(&g)
	if g.Hoje != 650 {
		t.Fatalf("a reserva deveria virar o custo real (650): %d", g.Hoje)
	}
	// o provedor de destino fica na auditoria da leitura
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'monitor_envio' AND acao = 'ler' AND dados->>'provedor_destino' = 'openai'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("auditoria da leitura com o provedor de destino: %d %v", n, err)
	}
}

// Fora de "un", só entra no ranking quem informou quantas unidades vêm na embalagem; o resto fica «não comparável».
func TestConcorrentesRankingIgnoraUnidadeNaoComparavel(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Unidades")
	b := carregarBase(t, c)
	item := itemConc(t, c, b, "Arroz branco 1 kg", "5,00")
	emp := empresaConc(t, c, "Atacado Unidades")
	kg := linhaConc("Arroz saco 5 kg", 1500, item)
	kg["unidade"] = "kg" // preço do saco inteiro: não é por unidade
	envioManual(t, c, emp, "2026-11-20", kg)
	var rk struct {
		Ultimos []map[string]any
	}
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if len(rk.Ultimos) != 0 {
		t.Fatalf("preço em kg sem quantidade não entra no ranking: %+v", rk)
	}
	// com a quantidade de unidades da embalagem, entra (preço por unidade = 15,00 ÷ 5)
	cx := linhaConc("Arroz fardo 5 kg", 1500, item)
	cx["unidade"], cx["qtd"] = "fardo", 5
	envioManual(t, c, emp, "2026-11-21", cx)
	c.do("GET", "/v1/precos-concorrentes/itens/"+item, nil).JSON(&rk)
	if len(rk.Ultimos) != 1 || rk.Ultimos[0]["preco_centavos"].(float64) != 300 {
		t.Fatalf("fardo com 5 unidades deveria entrar a 3,00: %+v", rk)
	}
	var l struct {
		Items []map[string]any
	}
	c.do("GET", "/v1/precos-concorrentes/itens", nil).JSON(&l)
	if len(l.Items) != 1 || l.Items[0]["menor_centavos"].(float64) != 300 {
		t.Fatalf("a tela do gestor também ignora o não comparável: %+v", l)
	}
	// mais de 300 linhas por vez não passa
	var muitas []map[string]any
	for i := 0; i < 301; i++ {
		muitas = append(muitas, linhaConc(fmt.Sprintf("Produto %d", i), 100, ""))
	}
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "manual", "valido_de": "2026-11-22"})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/gravar", map[string]any{"linhas": muitas}), 422)
}

// Excluir o envio não devolve o gasto do dia: o custo já pago continua contando para o teto (livro monitor_gastos_ia).
func TestConcorrentesExcluirEnvioNaoLibraTeto(t *testing.T) {
	ia := novaIAMonitor(t, encarteJSON)
	h := setupConcorrentes(t, ia, nil)
	c, _ := h.empresa("Mercado Exclusao")
	emp := empresaConc(t, c, "Concorrente Exclusao")
	expect(t, c.do("PUT", "/v1/precos-concorrentes/gasto/teto", map[string]any{"teto_diario_microusd": 13000}), 200)
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "Detergente 1,99"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+id+"/ler", nil), 200)
	expect(t, c.do("DELETE", "/v1/precos-concorrentes/envios/"+id, nil), 204)
	var g struct {
		Hoje int64 `json:"hoje_microusd"`
	}
	c.do("GET", "/v1/precos-concorrentes/gasto", nil).JSON(&g)
	if g.Hoje != 650 {
		t.Fatalf("o gasto do envio excluído deveria continuar no dia: %d", g.Hoje)
	}
	// 650 + reserva do pior caso (~12.206) cabe; a segunda leitura (1.300 + 12.206) não: apagar o envio não abriu espaço
	for _, esperado := range []int{200, 409} {
		r = c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "Detergente 1,99"})
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/ler", nil), esperado)
	}
}

// Renomear para um nome que já existe (sem diferenciar maiúsculas) dá conflito com a mesma mensagem, não 500.
func TestConcorrentesRenomearParaNomeExistenteDaConflito(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Nome Repetido")
	a, bb := empresaConc(t, c, "Atacadão Único"), empresaConc(t, c, "Rede Outra")
	r := c.do("PUT", "/v1/precos-concorrentes/empresas/"+bb, map[string]any{"nome": "atacadão único", "ativo": true})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Já existe um concorrente com este nome.") {
		t.Fatalf("mensagem do conflito mudou: %s", r.Body)
	}
	// o mesmo registro mantém o próprio nome (não é conflito consigo mesmo)
	expect(t, c.do("PUT", "/v1/precos-concorrentes/empresas/"+a, map[string]any{"nome": "Atacadão Único", "ativo": true}), 200)
}
