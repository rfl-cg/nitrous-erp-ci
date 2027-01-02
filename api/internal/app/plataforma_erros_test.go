package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
)

// CD-48: «Erros e desempenho» com origem, versão, empresas afetadas, issue e pedido de correção. Sentry e GitHub são falsos.

const tokenSentryCD48 = "sntrys_tokenSECRETOcd48"

type sentryDetalhado struct {
	mu        sync.Mutex
	problemas map[string][]map[string]any    // por projeto
	tarefas   map[string]bool                // códigos com a etiqueta «consumidor»
	tags      map[string]map[string][]string // id do problema → etiqueta → valores
	eventos   map[string]map[string]string   // id → etiquetas do último evento
	proibido  map[string]bool                // «tenant_id», «release», «stats», «event» → 403
	limitar   bool                           // etiquetas respondem 429 com Retry-After
	fora      bool
	prender   chan struct{} // as etiquetas esperam o canal fechar
	pedidos   map[string]int

	agora        time.Time            // o «hoje» do falso, o mesmo do serviço
	pontos       map[string][][]int64 // por projeto: [instante, quantidade]; ausente = ontem e hoje
	falhaStats   string               // projeto cuja contagem responde 500
	falhaTarefas bool                 // a busca por «has:consumidor» responde 500
	prenderBusca chan struct{}        // a busca por «has:consumidor» espera o canal fechar
	consultaDias string               // os parâmetros da última contagem
}

func novoSentryDetalhado() *sentryDetalhado {
	return &sentryDetalhado{problemas: map[string][]map[string]any{}, tarefas: map[string]bool{}, tags: map[string]map[string][]string{},
		eventos: map[string]map[string]string{}, proibido: map[string]bool{}, pedidos: map[string]int{}, pontos: map[string][][]int64{}}
}

func (f *sentryDetalhado) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // api/0/(projects/<org>/<projeto>|organizations/<org>/issues/<id>)/…
	f.mu.Lock()
	prender, busca := f.prender, f.prenderBusca
	f.mu.Unlock()
	if busca != nil && strings.Contains(r.URL.Query().Get("query"), "has:consumidor") {
		select {
		case <-busca:
		case <-r.Context().Done():
			return
		}
	}
	if prender != nil && len(partes) > 6 && partes[6] == "tags" {
		select {
		case <-prender:
		case <-r.Context().Done():
			return
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+tokenSentryCD48 || f.fora || len(partes) < 6 {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	enviar := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case partes[2] == "projects" && partes[5] == "issues":
		deTarefas := strings.Contains(r.URL.Query().Get("query"), "has:consumidor")
		if deTarefas {
			f.pedidos["tarefas"]++
			if f.falhaTarefas {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		lista := []map[string]any{}
		for _, p := range f.problemas[partes[4]] {
			if !deTarefas || f.tarefas[p["shortId"].(string)] {
				lista = append(lista, p)
			}
		}
		enviar(lista)
	case partes[2] == "projects" && partes[5] == "stats":
		f.pedidos["stats"]++
		if f.proibido["stats"] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.consultaDias = r.URL.RawQuery
		if f.falhaStats == partes[4] {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		pontos, ok := f.pontos[partes[4]]
		if !ok {
			n := int64(3)
			if strings.Contains(partes[4], "web") {
				n = 2
			}
			pontos = [][]int64{{f.agora.Add(-24 * time.Hour).Unix(), n}, {f.agora.Unix(), n + 1}}
		}
		enviar(pontos)
	case partes[2] == "organizations" && len(partes) == 8 && partes[6] == "events":
		f.pedidos["event"]++
		if f.proibido["event"] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		tags := []map[string]string{}
		for k, v := range f.eventos[partes[5]] {
			tags = append(tags, map[string]string{"key": k, "value": v})
		}
		enviar(map[string]any{"dateCreated": "2026-12-25T12:05:00Z", "tags": tags})
	case partes[2] == "organizations" && len(partes) == 9 && partes[6] == "tags":
		chave := partes[7]
		f.pedidos[chave]++
		if f.limitar {
			w.Header().Set("Retry-After", "600")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if f.proibido[chave] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		valores := []map[string]any{}
		for _, v := range f.tags[partes[5]][chave] {
			valores = append(valores, map[string]any{"value": v, "lastSeen": "2026-12-25T12:05:00Z"})
		}
		enviar(valores)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *sentryDetalhado) mudar(fn func()) { f.mu.Lock(); defer f.mu.Unlock(); fn() }

func (f *sentryDetalhado) quantos(chave string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pedidos[chave]
}

func problemaCD48(id, codigo, titulo, culprit, visto string) map[string]any {
	p := problema(codigo, titulo, culprit)
	p["id"] = id
	p["lastSeen"] = visto
	return p
}

const versaoCD48 = "0123456789abcdef0123456789abcdef01234567"

// cenarioErros monta três problemas (API, interface e tarefa) em duas empresas.
func cenarioErros(t *testing.T, comGitHub bool) (cenarioIssues, *sentryDetalhado) {
	t.Helper()
	f := novoSentryDetalhado()
	f.agora = time.Now() // o instante de agora, parado: um relógio no futuro venceria a sessão do console
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := setupIssues(t, comGitHub, func(cfg *config.Config) {
		cfg.Console.SentryURL, cfg.Console.SentryToken, cfg.Console.SentryOrg = srv.URL, tokenSentryCD48, "org"
		cfg.Console.SentryProj = "nitrous-api, nitrous-web"
	})
	c.h.app.Plataforma.Now = func() time.Time { return f.agora }
	c.h.empresa("Mercado Boa Vista")
	c.h.empresa("Casa das Tintas Aurora")
	var ids []string
	rows, err := c.h.db.Sys.Query(context.Background(), `SELECT id::text FROM tenants WHERE nome IN ('Mercado Boa Vista', 'Casa das Tintas Aurora') ORDER BY nome DESC`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 2 {
		t.Fatalf("empresas: %v", ids)
	}
	f.mudar(func() {
		f.problemas["nitrous-api"] = []map[string]any{
			problemaCD48("11", "NITROUS-API-1", "Falha ao emitir nota de joao@nitrous.test", "POST /v1/notas", "2026-12-25T12:30:00Z"),
			problemaCD48("12", "NITROUS-API-2", "Envio de e-mail recusado", "eventos.entrega", "2026-12-25T12:20:00Z"),
		}
		f.problemas["nitrous-web"] = []map[string]any{problemaCD48("21", "NITROUS-WEB-1", "TypeError", "/vendas/vendas/$id", "2026-12-25T12:10:00Z")}
		f.tarefas["NITROUS-API-2"] = true
		f.tags["11"] = map[string][]string{"release": {versaoCD48}, "tenant_id": ids}
		f.tags["12"] = map[string][]string{"release": {"v2"}, "tenant_id": {ids[0], "texto-livre"}}
		// o problema da interface não tem empresa: o evento veio de uma tela sem sessão
		f.tags["21"] = map[string][]string{"release": {versaoCD48}}
		f.eventos["11"] = map[string]string{"request_id": "req-abc-123", "usuario_id": "segredo-do-usuario"}
		f.eventos["12"] = map[string]string{"consumidor": "email.envio"}
	})
	return c, f
}

func problemasPorCodigo(m map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, i := range m["itens"].([]any) {
		x := i.(map[string]any)
		out[x["codigo"].(string)] = x
	}
	return out
}

func lerErros(t *testing.T, c cenarioIssues, rota string) map[string]any {
	t.Helper()
	r := c.dono.do("GET", "/v1/plataforma/erros"+rota, nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "SECRETO") || strings.Contains(string(r.Body), "segredo-do-usuario") {
		t.Fatalf("o token e o usuário não podem sair do servidor: %s", r.Body)
	}
	return r.M()
}

func TestPlataformaErrosOrigemEmpresasDetalheECorrecao(t *testing.T) {
	c, f := cenarioErros(t, true)

	p := lerErros(t, c, "/problemas")
	itens := problemasPorCodigo(p)
	if p["configurado"] != true || p["total"] != 3.0 || p["versao_visivel"] != true || p["empresas_visivel"] != true || p["issues_configurado"] != true {
		t.Fatalf("lista: %v", p)
	}
	a1, a2, web := itens["NITROUS-API-1"], itens["NITROUS-API-2"], itens["NITROUS-WEB-1"]
	if a1["origem"] != "api" || a1["versao"] != "0123456" || a1["empresas"] != 2.0 || a1["issue"] != nil {
		t.Fatalf("problema da API: %v", a1)
	}
	if a2["origem"] != "tarefas" || a2["versao"] != "v2" || a2["empresas"] != 1.0 {
		t.Fatalf("problema da tarefa: %v", a2)
	}
	if web["origem"] != "interface" || web["empresas"] != nil { // sem empresa: não informado, nunca zero
		t.Fatalf("problema da interface: %v", web)
	}
	for origem, quer := range map[string]string{"api": "NITROUS-API-1", "tarefas": "NITROUS-API-2", "interface": "NITROUS-WEB-1"} {
		r := lerErros(t, c, "/problemas?origem="+origem)
		if x := r["itens"].([]any); r["total"] != 1.0 || len(x) != 1 || x[0].(map[string]any)["codigo"] != quer {
			t.Fatalf("filtro %s: %v", origem, r)
		}
	}
	// a etiqueta já lida não é pedida de novo
	antes := f.quantos("release")
	lerErros(t, c, "/problemas")
	if f.quantos("release") != antes {
		t.Fatalf("a versão deveria vir do cache: %d → %d", antes, f.quantos("release"))
	}

	d := lerErros(t, c, "/problemas/NITROUS-API-1")
	nomes := []string{}
	for _, n := range d["empresas_nomes"].([]any) {
		nomes = append(nomes, n.(string))
	}
	if d["requisicao_id"] != "req-abc-123" || d["evento_disponivel"] != true || !slices.Equal(nomes, []string{"Casa das Tintas Aurora", "Mercado Boa Vista"}) {
		t.Fatalf("detalhe: %v", d)
	}
	if d2 := lerErros(t, c, "/problemas/NITROUS-API-2"); d2["tarefa"] != "email.envio" {
		t.Fatalf("detalhe da tarefa: %v", d2)
	}
	expect(t, c.dono.do("GET", "/v1/plataforma/erros/problemas/NITROUS-API-999", nil), 404)

	// dias: 14 posições, API e interface separadas
	dias := lerErros(t, c, "/por-dia")
	apiDias, webDias := dias["api"].([]any), dias["interface"].([]any)
	if dias["visivel"] != true || len(dias["dias"].([]any)) != 14 || apiDias[12] != 3.0 || apiDias[13] != 4.0 || webDias[13] != 3.0 {
		t.Fatalf("por dia: %v", dias)
	}

	// pedir correção: motivo obrigatório, uma issue só, sem o texto do erro (que cita uma pessoa)
	rota := "/v1/plataforma/erros/problemas/NITROUS-API-1/correcao"
	expect(t, c.dono.do("POST", rota, map[string]any{"motivo": "curto"}), 422)
	for range 2 {
		r := c.dono.do("POST", rota, map[string]any{"motivo": "impede a emissão de notas"})
		expect(t, r, 201)
		if r.M()["numero"] != 101.0 || r.M()["url"] != "https://github.com/exemplo/repo/issues/101" {
			t.Fatalf("correção: %s", r.Body)
		}
	}
	posts, textos := c.gh.quantas()
	if posts != 1 || strings.Contains(textos, "joao@") || !strings.Contains(textos, "sentry-id: NITROUS-API-1") || !strings.Contains(textos, `"sentry"`) {
		t.Fatalf("issue no GitHub: %d %s", posts, textos)
	}
	var n int
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'issue.abrir'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("auditoria: %d %v", n, err)
	}
	ligada := problemasPorCodigo(lerErros(t, c, "/problemas"))["NITROUS-API-1"]["issue"].(map[string]any)
	if ligada["numero"] != 101.0 || ligada["situacao"] != "nova" {
		t.Fatalf("issue ligada: %v", ligada)
	}
}

func TestPlataformaErrosSoDonoESemConfiguracao(t *testing.T) {
	c, _ := cenarioErros(t, true)
	outro, _ := c.h.empresa("Empresa Comum Erros")
	for _, r := range []struct {
		metodo, rota string
		corpo        any
	}{
		{"GET", "/v1/plataforma/erros/problemas", nil},
		{"GET", "/v1/plataforma/erros/por-dia", nil},
		{"GET", "/v1/plataforma/erros/problemas/NITROUS-API-1", nil},
		{"POST", "/v1/plataforma/erros/problemas/NITROUS-API-1/correcao", map[string]any{"motivo": "impede a emissão de notas"}},
	} {
		expect(t, c.h.anon().do(r.metodo, r.rota, r.corpo), 401)
		expect(t, outro.do(r.metodo, r.rota, r.corpo), 404)
	}
	if posts, _ := c.gh.quantas(); posts != 0 {
		t.Fatalf("quem não é o dono abriu issue: %d", posts)
	}

	sem := setupIssues(t, false, nil)
	p := lerErros(t, sem, "/problemas")
	if p["configurado"] != false || len(p["itens"].([]any)) != 0 || p["issues_configurado"] != false {
		t.Fatalf("sem Sentry: %v", p)
	}
	if d := lerErros(t, sem, "/por-dia"); d["visivel"] != false {
		t.Fatalf("sem Sentry: %v", d)
	}
	expect(t, sem.dono.do("POST", "/v1/plataforma/erros/problemas/X-1/correcao", map[string]any{"motivo": "impede a emissão de notas"}), 404)
}

func TestPlataformaErrosRecusaEscondeSoAColuna(t *testing.T) {
	c, f := cenarioErros(t, false)
	f.mudar(func() { f.proibido["tenant_id"], f.proibido["stats"], f.proibido["event"] = true, true, true })
	p := lerErros(t, c, "/problemas")
	a1 := problemasPorCodigo(p)["NITROUS-API-1"]
	if p["empresas_visivel"] != false || p["versao_visivel"] != true || a1["versao"] != "0123456" || a1["empresas"] != nil || p["issues_configurado"] != false {
		t.Fatalf("403 nas empresas esconde só essa coluna: %v", p)
	}
	if d := lerErros(t, c, "/por-dia"); d["visivel"] != false {
		t.Fatalf("403 nas contagens esconde o gráfico: %v", d)
	}
	if d := lerErros(t, c, "/problemas/NITROUS-API-1"); d["evento_disponivel"] != false || d["versao"] != "0123456" || len(d["empresas_nomes"].([]any)) != 0 {
		t.Fatalf("403 no evento e nas empresas: %v", d)
	}
}

func TestPlataformaErrosLimiteDoSentryPedePausa(t *testing.T) {
	c, f := cenarioErros(t, false)
	agora := f.agora
	c.h.app.Plataforma.Now = func() time.Time { return agora }
	f.mudar(func() { f.limitar = true })
	p := lerErros(t, c, "/problemas")
	if a1 := problemasPorCodigo(p)["NITROUS-API-1"]; a1["versao"] != nil || a1["empresas"] != nil || a1["versao_falhou"] != true || a1["empresas_falhou"] != true || p["total"] != 3.0 {
		t.Fatalf("429 não esconde a lista: %v", p)
	}
	lidos := f.quantos("release") + f.quantos("tenant_id") + f.quantos("tarefas")
	agora = agora.Add(5 * time.Minute) // o cache da falha venceu, mas o Retry-After pediu 10 minutos
	lerErros(t, c, "/problemas")
	if n := f.quantos("release") + f.quantos("tenant_id") + f.quantos("tarefas"); n != lidos {
		t.Fatalf("durante a pausa o Sentry não é chamado: %d → %d", lidos, n)
	}
	f.mudar(func() { f.limitar = false })
	agora = agora.Add(6 * time.Minute)
	if a1 := problemasPorCodigo(lerErros(t, c, "/problemas"))["NITROUS-API-1"]; a1["versao"] != "0123456" {
		t.Fatalf("depois da pausa volta a ler: %v", a1)
	}
}

func TestPlataformaErrosSentryForaEAListaBaseNaoEspera(t *testing.T) {
	c, f := cenarioErros(t, false)
	prender := make(chan struct{})
	f.mudar(func() { f.prender = prender })
	defer close(prender)

	ctx, cancela := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancela()
	base := make(chan int, 1)
	go func() {
		r := c.dono.do("GET", "/v1/plataforma/erros", nil)
		base <- r.Status
	}()
	select {
	case s := <-base:
		if s != 200 {
			t.Fatalf("lista base: %d", s)
		}
	case <-ctx.Done():
		t.Fatal("a lista base esperou pelos detalhes")
	}
	// os detalhes respondem dentro do prazo, sem o que ficou preso
	p := lerErros(t, c, "/problemas")
	if a1 := problemasPorCodigo(p)["NITROUS-API-1"]; a1["empresas"] != nil || a1["empresas_falhou"] != true || p["total"] != 3.0 {
		t.Fatalf("detalhe preso: %v", p)
	}

	// Sentry fora depois de uma leitura boa: a lista segue com o último resultado
	f.mudar(func() { f.prender, f.fora = nil, true })
	c.h.app.Plataforma.Now = func() time.Time { return f.agora.Add(10 * time.Minute) }
	p = lerErros(t, c, "/problemas")
	if p["disponivel"] != false || p["total"] != 3.0 {
		t.Fatalf("Sentry fora: %v", p)
	}
}

func TestPlataformaErrosPorDiaNaoMostraZeroNoQueNaoFoiLido(t *testing.T) {
	for projeto, quer := range map[string][2]string{"nitrous-api": {"api", "interface"}, "nitrous-web": {"interface", "api"}} {
		t.Run(projeto, func(t *testing.T) {
			c, f := cenarioErros(t, false)
			f.mudar(func() { f.falhaStats = projeto })
			d := lerErros(t, c, "/por-dia")
			if _, tem := d[quer[0]]; tem || d["disponivel"] != false || d["atualizado_em"] == nil || len(d[quer[1]].([]any)) != 14 {
				t.Fatalf("sem a contagem de %s: %v", projeto, d)
			}
		})
	}
}

// Às 22h de 31/12 em Brasília já é 01/01 em UTC: o último dia da contagem continua sendo 31/12.
func TestPlataformaErrosPorDiaUsaODiaDeBrasilia(t *testing.T) {
	c, f := cenarioErros(t, false)
	noite := time.Date(2026, 12, 31, 22, 0, 0, 0, br.Fuso)
	f.mudar(func() {
		f.pontos["nitrous-api"] = [][]int64{{noite.Add(-23 * time.Hour).Unix(), 7}, {noite.Add(-time.Hour).Unix(), 2}, {noite.Unix(), 3}}
		f.pontos["nitrous-web"] = [][]int64{}
	})
	c.h.app.Plataforma.Now = func() time.Time { return noite }
	d := lerErros(t, c, "/por-dia")
	dias, api := d["dias"].([]any), d["api"].([]any)
	if dias[0] != "2026-12-18" || dias[13] != "2026-12-31" || api[13] != 5.0 || api[12] != 7.0 || d["interface"].([]any)[13] != 0.0 {
		t.Fatalf("dias de Brasília: %v", d)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if q := f.consultaDias; !strings.Contains(q, "resolution=1h") || !strings.Contains(q, "since="+strconv.FormatInt(time.Date(2026, 12, 18, 0, 0, 0, 0, br.Fuso).Unix(), 10)) {
		t.Fatalf("consulta ao Sentry: %s", q)
	}
}

func TestPlataformaErrosTarefasSemLeituraNaoViraListaVazia(t *testing.T) {
	c, f := cenarioErros(t, false)
	f.mudar(func() { f.falhaTarefas = true })
	p := lerErros(t, c, "/problemas?origem=tarefas")
	if p["tarefas_incompleta"] != true || p["total"] != 0.0 {
		t.Fatalf("tarefas sem leitura: %v", p)
	}
}

func TestPlataformaErrosLeituraAnteriorLevaAData(t *testing.T) {
	c, f := cenarioErros(t, false)
	lerErros(t, c, "/problemas")
	f.mudar(func() { f.fora = true })
	c.h.app.Plataforma.Now = func() time.Time { return f.agora.Add(10 * time.Minute) }
	a1 := problemasPorCodigo(lerErros(t, c, "/problemas"))["NITROUS-API-1"]
	if a1["versao"] != "0123456" || a1["versao_lida_em"] == nil || a1["empresas"] != 2.0 || a1["empresas_lida_em"] == nil || a1["versao_falhou"] != false {
		t.Fatalf("leitura anterior: %v", a1)
	}
}

// A leitura da API parou há 3 dias: o período termina nela, e a interface, lida hoje, não alcança o começo dele.
func TestPlataformaErrosPorDiaContagemAntigaNaoViraZeroNoOutro(t *testing.T) {
	c, f := cenarioErros(t, false)
	noite := time.Date(2026, 12, 28, 22, 0, 0, 0, br.Fuso)
	agora := noite
	c.h.app.Plataforma.Now = func() time.Time { return agora }
	lerErros(t, c, "/por-dia")
	f.mudar(func() { f.falhaStats = "nitrous-api" })
	agora = noite.Add(72 * time.Hour)
	d := lerErros(t, c, "/por-dia")
	if _, tem := d["interface"]; tem || d["disponivel"] != false || d["dias"].([]any)[13] != "2026-12-28" || len(d["api"].([]any)) != 14 {
		t.Fatalf("contagem antiga: %v", d)
	}
}

func TestPlataformaErrosVinculoSemConsultaNaoViraSemIssue(t *testing.T) {
	c, f := cenarioErros(t, true)
	rota := "/v1/plataforma/erros/problemas/NITROUS-API-1/correcao"
	expect(t, c.dono.do("POST", rota, map[string]any{"motivo": "impede a emissão de notas"}), 201)
	// a busca de tarefas gasta o prazo inteiro (o cliente de teste espera mais do que ele)
	c.h.app.Plataforma.ComHTTP(&http.Client{Timeout: 30 * time.Second})
	busca := make(chan struct{})
	f.mudar(func() { f.prenderBusca = busca })
	defer close(busca)
	a1 := problemasPorCodigo(lerErros(t, c, "/problemas"))["NITROUS-API-1"]
	if a1["issue"] != nil || a1["issue_nao_consultada"] != true {
		t.Fatalf("vínculo sem consulta: %v", a1)
	}
	r := c.dono.do("POST", rota, map[string]any{"motivo": "impede a emissão de notas"})
	expect(t, r, 201)
	if posts, _ := c.gh.quantas(); r.M()["numero"] != 101.0 || posts != 1 {
		t.Fatalf("pedir de novo devolve a issue existente: %d %s", posts, r.Body)
	}
}
