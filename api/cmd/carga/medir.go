package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// cenario é uma chamada medida. monta devolve método, caminho (já com query) e corpo para cada requisição, com valores
// sorteados (datas, termos, ids) para a medição não ficar só no cache do banco.
type cenario struct {
	grupo, nome string
	maxN        int // 0 = sem limite (cenários que levam dezenas de segundos por chamada rodam menos vezes)
	monta       func(r *rand.Rand, a *amostra) (metodo, caminho string, corpo any)
}

// amostra guarda ids reais lidos da API depois da semeadura.
type amostra struct {
	mu                      sync.Mutex
	tokenEm                 time.Time
	base, token             string
	lojas                   []string
	clientes, vendas, itens []string
	vendedores              []string
	sitVenda, sitOrc        []string
	widgets                 []map[string]any
	cliNomes                []string
}

type resultado struct {
	cenario    cenario
	lat        []time.Duration
	erros      int
	status     map[int]int
	amostraErr string
	total      time.Duration
}

func pct(l []time.Duration, p float64) time.Duration {
	if len(l) == 0 {
		return 0
	}
	i := int(float64(len(l)-1) * p)
	return l[i]
}

func ms(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d.Microseconds())/1000) }

func escolhe(r *rand.Rand, l []string) string {
	if len(l) == 0 {
		return ""
	}
	return l[r.Intn(len(l))]
}

func janela(r *rand.Rand, dias int) (string, string) {
	ate := time.Now().AddDate(0, 0, -r.Intn(600))
	return ate.AddDate(0, 0, -dias).Format("2006-01-02"), ate.Format("2006-01-02")
}

func q(kv ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			v.Set(kv[i], kv[i+1])
		}
	}
	return "?" + v.Encode()
}

func (a *amostra) get(c *http.Client, path string, out any) error {
	req, _ := http.NewRequest("GET", a.base+"/v1"+path, nil)
	req.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("GET %s: %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

var termosCliente = []string{"silva", "ana", "souza 1", "carlos", "oliveira", "fernanda", "1234", "lima", "rafael s"}
var termosItem = []string{"parafuso", "cabo aco", "P0012", "tinta", "7890000", "lampada", "inox", "S0100", "reforcado", "fita"}

func cenarios() []cenario {
	// extra devolve filtros próprios do relatório; com semPeriodo, o relatório não aceita de/ate.
	rel := func(id string, semPeriodo bool, extra func(r *rand.Rand) []string) cenario {
		return cenario{"relatórios", "relatório " + id, 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			kv := []string{"per_page", "50"}
			if !semPeriodo {
				de, ate := janela(r, 30+r.Intn(150))
				kv = append(kv, "de", de, "ate", ate)
			}
			if extra != nil {
				kv = append(kv, extra(r)...)
			}
			return "GET", "/relatorios/" + id + q(kv...), nil
		}}
	}
	return []cenario{
		{"painel", "GET /painel/inicial", 0, func(r *rand.Rand, a *amostra) (string, string, any) { return "GET", "/painel/inicial", nil }},
		{"painel", "POST /painel/dados (modelo dono, 30 dias)", 12, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 30)
			return "POST", "/painel/dados", map[string]any{"de": de, "ate": ate, "comparar": "anterior", "lojas": []string{}, "widgets": a.widgets}
		}},
		{"painel", "POST /painel/dados (modelo dono, 12 meses, ano passado)", 12, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 365)
			return "POST", "/painel/dados", map[string]any{"de": de, "ate": ate, "comparar": "ano_passado", "lojas": []string{a.lojas[r.Intn(len(a.lojas))]}, "widgets": a.widgets}
		}},

		{"vendas", "GET /vendas (1ª página)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/vendas" + q("per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (período + situação)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/vendas" + q("de", de, "ate", ate, "situacao_id", escolhe(r, a.sitVenda), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (cliente)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/vendas" + q("cliente_id", escolhe(r, a.clientes), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (vendedor + loja)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/vendas" + q("vendedor_id", escolhe(r, a.vendedores), "loja_id", escolhe(r, a.lojas), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (por item)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/vendas" + q("item_id", escolhe(r, a.itens), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (busca q=)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/vendas" + q("q", escolhe(r, a.cliNomes), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (página funda, 2000)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/vendas" + q("page", fmt.Sprint(1500+r.Intn(500)), "per_page", "20"), nil
		}},
		{"vendas", "GET /orcamentos (período)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 90)
			return "GET", "/orcamentos" + q("de", de, "ate", ate, "per_page", "20"), nil
		}},
		{"vendas", "GET /orcamentos (vencidos)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/orcamentos" + q("vencidos", "true", "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas/{id} (detalhe)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/vendas/" + escolhe(r, a.vendas), nil
		}},
		{"vendas", "GET /vendas/comissoes", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/vendas/comissoes" + q("de", de, "ate", ate), nil
		}},

		{"cadastros", "GET /clientes (1ª página)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/clientes" + q("per_page", "25", "sort", "nome", "order", "asc"), nil
		}},
		{"cadastros", "GET /clientes (autocomplete q=)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/clientes" + q("q", escolhe(r, termosCliente), "per_page", "10"), nil
		}},
		{"cadastros", "GET /clientes (cidade + UF, ordenado)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/clientes" + q("uf", "SP", "cidade", "Campinas", "sort", "nome", "per_page", "25"), nil
		}},
		{"cadastros", "GET /clientes (situação financeira atrasado)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/clientes" + q("situacao", "atrasado", "per_page", "25"), nil
		}},
		{"cadastros", "GET /clientes (página funda)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/clientes" + q("page", fmt.Sprint(400+r.Intn(300)), "per_page", "25", "sort", "nome"), nil
		}},
		{"cadastros", "GET /clientes/resumo", 0, func(r *rand.Rand, a *amostra) (string, string, any) { return "GET", "/clientes/resumo", nil }},
		{"cadastros", "GET /clientes/{id}", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/clientes/" + escolhe(r, a.clientes), nil
		}},
		{"itens", "GET /itens/sugestoes (autocomplete)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/itens/sugestoes" + q("q", escolhe(r, termosItem), "limite", "20", "uso", "venda"), nil
		}},
		{"itens", "GET /produtos (1ª página)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/produtos" + q("per_page", "25", "sort", "nome"), nil
		}},
		{"itens", "GET /produtos (busca q=)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/produtos" + q("q", escolhe(r, termosItem), "per_page", "25"), nil
		}},
		{"itens", "GET /produtos (estoque abaixo do mínimo)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/produtos" + q("situacao_estoque", "abaixo_minimo", "loja_id", escolhe(r, a.lojas), "per_page", "25"), nil
		}},
		{"itens", "GET /produtos/resumo", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/produtos/resumo" + q("loja_id", escolhe(r, a.lojas)), nil
		}},
		{"itens", "GET /produtos/{id}/movimentacoes", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 180)
			return "GET", "/produtos/" + escolhe(r, a.itens) + "/movimentacoes" + q("de", de, "ate", ate), nil
		}},
		{"itens", "GET /estoque/reposicao", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/estoque/reposicao" + q("loja_id", escolhe(r, a.lojas)), nil
		}},

		{"financeiro", "GET /financeiro/contas-a-receber (1ª página)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/financeiro/contas-a-receber" + q("per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-receber (atrasadas)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/financeiro/contas-a-receber" + q("status", "atrasado", "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-receber (período, ordem por valor)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 30)
			return "GET", "/financeiro/contas-a-receber" + q("de", de, "ate", ate, "sort", "valor", "order", "desc", "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-receber (cliente)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/financeiro/contas-a-receber" + q("pessoa_id", escolhe(r, a.clientes), "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-pagar (período)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 30)
			return "GET", "/financeiro/contas-a-pagar" + q("de", de, "ate", ate, "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-pagar (busca q=)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/financeiro/contas-a-pagar" + q("q", fmt.Sprint("despesa carga ", r.Intn(1000)), "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-bancarias (saldo)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/financeiro/contas-bancarias", nil
		}},
		{"financeiro", "GET /financeiro/resumo", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/financeiro/resumo" + q("de", de, "ate", ate), nil
		}},
		{"financeiro", "GET /financeiro/fluxo-de-caixa (diário)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/financeiro/fluxo-de-caixa" + q("relatorio", "diario", "de", de, "ate", ate), nil
		}},
		{"financeiro", "GET /financeiro/dre (12 meses)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 365)
			return "GET", "/financeiro/dre" + q("buscar_por", "competencia", "de", de, "ate", ate), nil
		}},
		{"financeiro", "GET /financeiro/boletos", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/financeiro/boletos" + q("per_page", "25"), nil
		}},
		{"fiscal", "GET /fiscal/nfe (1ª página)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/fiscal/nfe" + q("per_page", "25"), nil
		}},
		{"fiscal", "GET /fiscal/nfe (autorizadas, período)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/fiscal/nfe" + q("situacao", "autorizada", "de", de, "ate", ate, "sort", "valor", "order", "desc", "per_page", "25"), nil
		}},
		{"fiscal", "GET /fiscal/nfce (1ª página)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			return "GET", "/fiscal/nfce" + q("per_page", "25"), nil
		}},
		rel("vendas", false, nil),
		rel("produtos-vendidos", false, nil),
		rel("clientes-que-mais-compram", false, nil),
		rel("curva-abc-produtos", false, nil),
		rel("curva-abc-clientes", false, nil),
		rel("contas-a-receber", false, nil),
		rel("contas-a-pagar", false, nil),
		rel("extrato", false, nil),
		rel("estoque", true, nil),
		rel("movimentacoes-estoque", false, nil),
		rel("comissoes-produtos", false, nil),
		rel("clientes-inativos", true, nil),
		rel("orcamentos", false, nil),
		rel("nfe", false, nil),
		{"escrita", "POST /orcamentos (criar)", 0, func(r *rand.Rand, a *amostra) (string, string, any) {
			n := 1 + r.Intn(4)
			itens := make([]map[string]any, n)
			for i := range itens {
				itens[i] = map[string]any{"item_id": escolhe(r, a.itens), "quantidade": fmt.Sprint(1 + r.Intn(5))}
			}
			return "POST", "/orcamentos", map[string]any{"data": time.Now().Format("2006-01-02"), "cliente_id": escolhe(r, a.clientes), "itens": itens, "observacoes": "carga D-09"}
		}},
	}
}

func medir(args []string) error {
	fs := flag.NewFlagSet("medir", flag.ExitOnError)
	api := fs.String("api", "http://127.0.0.1:18481", "URL da API de teste")
	conc := fs.Int("c", 10, "requisições simultâneas (máx. 20)")
	n := fs.Int("n", 60, "requisições por cenário")
	mistura := fs.Int("mistura", 600, "requisições na rodada mista (todos os cenários sorteados)")
	saida := fs.String("saida", "", "arquivo Markdown do relatório (além da tela)")
	filtro := fs.String("so", "", "só cenários cujo nome contém este texto")
	rotulo := fs.String("rotulo", "", "rótulo da rodada no relatório (ex.: antes, depois)")
	widgets := fs.Bool("widgets", false, "D-10: só mede cada widget do painel sozinho (3 chamadas seguidas, mostra a mediana)")
	fs.Parse(args)
	if *conc > 20 {
		return fmt.Errorf("simultaneidade máxima: 20 (a máquina é compartilhada)")
	}
	if u, err := url.Parse(*api); err != nil || !(strings.HasPrefix(u.Host, "127.0.0.1") || strings.HasPrefix(u.Host, "localhost")) {
		return fmt.Errorf("recusado: a API de carga precisa ser local, não %q", *api)
	}
	client := &http.Client{Timeout: 180 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 32}}
	a := &amostra{base: *api}

	var tok struct {
		Access string `json:"access_token"`
	}
	b, _ := json.Marshal(map[string]string{"email": emailCarga, "senha": senhaCarga})
	resp, err := client.Post(*api+"/v1/auth/login", "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	_ = json.NewDecoder(resp.Body).Decode(&tok)
	resp.Body.Close()
	if tok.Access == "" {
		return fmt.Errorf("login falhou (%d)", resp.StatusCode)
	}
	a.token, a.tokenEm = tok.Access, time.Now()
	if err := a.prepara(client); err != nil {
		return err
	}

	if *widgets {
		return medirWidgets(client, a)
	}
	todos := cenarios()
	var sel []cenario
	for _, c := range todos {
		if *filtro == "" || strings.Contains(c.nome, *filtro) {
			sel = append(sel, c)
		}
	}
	var res []*resultado
	for _, c := range sel {
		fmt.Fprintf(os.Stderr, "medindo %s\n", c.nome)
		nn, aq := *n, 3
		if c.maxN > 0 && nn > c.maxN {
			nn, aq = c.maxN, 0
		}
		rr := rodar(client, a, []cenario{c}, nn, *conc, aq)
		res = append(res, rr)
	}
	var mix *resultado
	if *mistura > 0 {
		fmt.Fprintf(os.Stderr, "rodada mista (%d requisições, %d simultâneas)\n", *mistura, *conc)
		var leves []cenario
		for _, c := range sel {
			if c.maxN == 0 {
				leves = append(leves, c)
			}
		}
		mix = rodar(client, a, leves, *mistura, *conc, 0) // sem o painel: sozinho ele já leva dezenas de segundos por chamada
	}
	return relatorio(res, mix, *saida, *rotulo, *n, *conc)
}

func (a *amostra) tokenAtual(c *http.Client) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.tokenEm) > 8*time.Minute {
		a.login(c)
	}
	return a.token
}

func (a *amostra) renova(c *http.Client) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.tokenEm) > 5*time.Second {
		a.login(c)
	}
}

// login pega um token novo (o de acesso dura 15 minutos; a medição dura mais). Chamar com a.mu preso.
func (a *amostra) login(c *http.Client) {
	b, _ := json.Marshal(map[string]string{"email": emailCarga, "senha": senhaCarga})
	resp, err := c.Post(a.base+"/v1/auth/login", "application/json", bytes.NewReader(b))
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var tok struct {
		Access string `json:"access_token"`
	}
	if json.NewDecoder(resp.Body).Decode(&tok) == nil && tok.Access != "" {
		a.token, a.tokenEm = tok.Access, time.Now()
	}
}

func (a *amostra) prepara(c *http.Client) error {
	var lojas []struct {
		ID string `json:"id"`
	}
	if err := a.get(c, "/lojas", &lojas); err != nil {
		return err
	}
	for _, l := range lojas {
		a.lojas = append(a.lojas, l.ID)
	}
	ids := func(path string, campo string) ([]string, []map[string]any, error) {
		var out struct {
			Items []map[string]any `json:"items"`
		}
		if err := a.get(c, path, &out); err != nil {
			return nil, nil, err
		}
		var l []string
		for _, it := range out.Items {
			if s, ok := it[campo].(string); ok {
				l = append(l, s)
			}
		}
		return l, out.Items, nil
	}
	var err error
	var itsC, itsV []map[string]any
	for _, pg := range []int{1, 50, 300, 700} {
		l, its, e := ids(fmt.Sprintf("/clientes?per_page=50&page=%d", pg), "id")
		if e != nil {
			return e
		}
		a.clientes = append(a.clientes, l...)
		itsC = append(itsC, its...)
	}
	for _, it := range itsC {
		if s, ok := it["nome"].(string); ok && len(a.cliNomes) < 40 {
			p := strings.Fields(strings.ToLower(s))
			if len(p) > 1 {
				a.cliNomes = append(a.cliNomes, p[0]+" "+p[1])
			}
		}
		if s, ok := it["vendedor_id"].(string); ok {
			a.vendedores = append(a.vendedores, s)
		}
	}
	for _, pg := range []int{1, 100, 1000, 3000} {
		l, its, e := ids(fmt.Sprintf("/vendas?per_page=50&page=%d", pg), "id")
		if e != nil {
			return e
		}
		a.vendas = append(a.vendas, l...)
		itsV = append(itsV, its...)
	}
	for _, it := range itsV {
		if s, ok := it["vendedor_id"].(string); ok {
			a.vendedores = append(a.vendedores, s)
		}
	}
	for _, pg := range []int{1, 40, 200} {
		l, _, e := ids(fmt.Sprintf("/produtos?per_page=50&page=%d", pg), "id")
		if e != nil {
			return e
		}
		a.itens = append(a.itens, l...)
	}
	if l, _, e := ids("/funcionarios?per_page=20", "id"); e == nil {
		a.vendedores = append(a.vendedores, l...)
	}
	var sits []struct{ ID, Etapa, Nome string }
	if err = a.get(c, "/situacoes-pedido", &sits); err != nil {
		return err
	}
	for _, s := range sits {
		if s.Etapa == "venda" {
			a.sitVenda = append(a.sitVenda, s.ID)
		} else {
			a.sitOrc = append(a.sitOrc, s.ID)
		}
	}
	var ini struct {
		Itens []map[string]any `json:"itens"`
	}
	if err = a.get(c, "/painel/inicial", &ini); err != nil {
		return err
	}
	for _, w := range ini.Itens { // o corpo de /painel/dados só aceita uid, tipo e opcoes
		a.widgets = append(a.widgets, map[string]any{"uid": w["uid"], "tipo": w["tipo"], "opcoes": w["opcoes"]})
	}
	if len(a.clientes) == 0 || len(a.vendas) == 0 || len(a.itens) == 0 {
		return fmt.Errorf("amostra vazia (clientes=%d vendas=%d itens=%d): rode `carga semear` antes", len(a.clientes), len(a.vendas), len(a.itens))
	}
	if len(a.vendedores) == 0 {
		a.vendedores = []string{""}
	}
	fmt.Fprintf(os.Stderr, "amostra: %d clientes, %d vendas, %d produtos, %d widgets do painel\n", len(a.clientes), len(a.vendas), len(a.itens), len(a.widgets))
	return nil
}

// rodar dispara n requisições (sorteando entre os cenários dados) com conc trabalhadores; as primeiras aquec são descartadas.
func rodar(client *http.Client, a *amostra, cs []cenario, n, conc, aquec int) *resultado {
	res := &resultado{cenario: cs[0], status: map[int]int{}}
	if len(cs) > 1 {
		res.cenario = cenario{nome: "mistura"}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	trab := make(chan int)
	do := func(r *rand.Rand, i int, medido bool) {
		c := cs[r.Intn(len(cs))]
		metodo, caminho, corpo := c.monta(r, a)
		var rd io.Reader
		if corpo != nil {
			b, _ := json.Marshal(corpo)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(metodo, a.base+"/v1"+caminho, rd)
		req.Header.Set("Authorization", "Bearer "+a.tokenAtual(client))
		if corpo != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		t0 := time.Now()
		resp, err := client.Do(req)
		code := 0
		var msg string
		if err == nil {
			bs, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			code = resp.StatusCode
			if code == 401 {
				a.renova(client)
			}
			if code >= 400 {
				msg = fmt.Sprintf("%s %s -> %d %s", metodo, caminho, code, strings.TrimSpace(string(bs[:min(len(bs), 160)])))
			}
		} else {
			msg = err.Error()
		}
		d := time.Since(t0)
		if !medido {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		res.status[code]++
		if code == 0 || code >= 400 {
			res.erros++
			if res.amostraErr == "" {
				res.amostraErr = msg
			}
			return
		}
		res.lat = append(res.lat, d)
	}
	for i := 0; i < aquec; i++ {
		do(rand.New(rand.NewSource(int64(i))), i, false)
	}
	t0 := time.Now()
	for w := 0; w < conc; w++ {
		wg.Add(1)
		go func(w int) { //jobs:ok gerador de carga deve abortar se um trabalhador falhar, sem produzir medições parciais
			defer wg.Done()
			r := rand.New(rand.NewSource(time.Now().UnixNano() + int64(w)))
			for i := range trab {
				do(r, i, true)
			}
		}(w)
	}
	for i := 0; i < n; i++ {
		trab <- i
	}
	close(trab)
	wg.Wait()
	res.total = time.Since(t0)
	sort.Slice(res.lat, func(i, j int) bool { return res.lat[i] < res.lat[j] })
	return res
}

func relatorio(res []*resultado, mix *resultado, saida, rotulo string, n, conc int) error {
	var sb strings.Builder
	fmt.Fprintf(&sb, "### Rodada %q: %d requisições por cenário, %d simultâneas (latências em ms; erros = HTTP >= 400 ou falha)\n\n", rotulo, n, conc)
	sb.WriteString("| Grupo | Cenário | ok | erros | p50 | p95 | p99 | máx |\n|---|---|---:|---:|---:|---:|---:|---:|\n")
	sorted := append([]*resultado(nil), res...)
	sort.SliceStable(sorted, func(i, j int) bool { return pct(sorted[i].lat, .95) > pct(sorted[j].lat, .95) })
	for _, r := range sorted {
		fmt.Fprintf(&sb, "| %s | %s | %d | %d | %s | %s | %s | %s |\n", r.cenario.grupo, r.cenario.nome, len(r.lat), r.erros,
			ms(pct(r.lat, .5)), ms(pct(r.lat, .95)), ms(pct(r.lat, .99)), ms(pct(r.lat, 1)))
	}
	if mix != nil {
		taxa := float64(len(mix.lat)+mix.erros) / mix.total.Seconds()
		fmt.Fprintf(&sb, "\n**Rodada mista**: %d ok, %d erros, %.1f req/s; p50 %s, p95 %s, p99 %s ms.\n", len(mix.lat), mix.erros, taxa,
			ms(pct(mix.lat, .5)), ms(pct(mix.lat, .95)), ms(pct(mix.lat, .99)))
	}
	var falhas []string
	for _, r := range res {
		if r.erros > 0 {
			falhas = append(falhas, fmt.Sprintf("- %s: %d erros (ex.: `%s`)", r.cenario.nome, r.erros, r.amostraErr))
		}
	}
	if len(falhas) > 0 {
		sb.WriteString("\nErros:\n" + strings.Join(falhas, "\n") + "\n")
	}
	fmt.Println(sb.String())
	if saida != "" {
		return os.WriteFile(saida, []byte(sb.String()), 0o644)
	}
	return nil
}

// medirWidgets (D-10) pede cada widget do painel sozinho, nos últimos 30 dias com comparação, e mostra a mediana de 3 chamadas:
// aponta qual widget ainda pesa depois dos resumos.
func medirWidgets(client *http.Client, a *amostra) error {
	r := rand.New(rand.NewSource(10))
	de, ate := janela(r, 30)
	fmt.Println("| widget | mediana (ms) | status |")
	fmt.Println("|---|---:|---|")
	for _, w := range a.widgets {
		var ds []time.Duration
		status := ""
		for i := 0; i < 3; i++ {
			ini := time.Now()
			var out map[string]struct {
				Status string `json:"status"`
			}
			if err := a.postJSON(client, "/painel/dados", map[string]any{"de": de, "ate": ate, "comparar": "anterior", "lojas": []string{}, "widgets": []map[string]any{w}}, &out); err != nil {
				return err
			}
			ds = append(ds, time.Since(ini))
			status = out[fmt.Sprint(w["uid"])].Status
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		fmt.Printf("| %v | %d | %s |\n", w["tipo"], ds[1].Milliseconds(), status)
	}
	return nil
}

func (a *amostra) postJSON(c *http.Client, path string, body, out any) error {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", a.base+"/v1"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.tokenAtual(c))
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("POST %s: %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
