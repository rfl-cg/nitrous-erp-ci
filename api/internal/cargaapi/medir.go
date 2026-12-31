package cargaapi

import (
	"bytes"
	"encoding/json"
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

	"nitrous/api/internal/platform/rede"
)

// Cenario é uma chamada medida. Monta devolve método, caminho (já com query) e corpo para cada requisição, com valores
// sorteados (datas, termos, ids) para a medição não ficar só no cache do banco.
// Credenciais da empresa semeada por `carga semear`.
const (
	SenhaCarga = "Carga-d09-Senha!1"
	EmailCarga = "carga@nitrous.test"
)

// maxResposta é o teto de cada resposta lida: a maior lista medida fica bem abaixo.
const maxResposta = 64 << 20

type Cenario struct {
	Grupo, Nome string
	MaxN        int // 0 = sem limite (cenários que levam dezenas de segundos por chamada rodam menos vezes)
	Monta       func(r *rand.Rand, a *Amostra) (metodo, caminho string, corpo any)
}

// Amostra guarda ids reais lidos da API depois da semeadura.
type Amostra struct {
	mu                      sync.Mutex
	tokenEm                 time.Time
	base, token             string
	email, senha            string
	Formas                  []string // formas de pagamento (criar venda)
	Lojas                   []string
	Clientes, Vendas, Itens []string
	Vendedores              []string
	SitVenda, SitOrc        []string
	Widgets                 []map[string]any
	CliNomes                []string
}

type Resultado struct {
	Cenario    Cenario
	lat        []time.Duration
	erros      int
	status     map[int]int
	amostraErr string
	total      time.Duration
}

// amostras resume o resultado para o orçamento: p95, requisições ok e erros.
func (r *Resultado) amostras() Medida {
	return Medida{P95: pct(r.lat, .95), OK: len(r.lat), Erros: r.erros}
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

func (a *Amostra) get(c *http.Client, path string, out any) error {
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
	return rede.LerJSON(resp.Body, maxResposta, out)
}

var termosCliente = []string{"silva", "ana", "souza 1", "carlos", "oliveira", "fernanda", "1234", "lima", "rafael s"}
var termosItem = []string{"parafuso", "cabo aco", "P0012", "tinta", "7890000", "lampada", "inox", "S0100", "reforcado", "fita"}

func cenarios() []Cenario {
	// extra devolve filtros próprios do relatório; com semPeriodo, o relatório não aceita de/ate.
	rel := func(id string, semPeriodo bool, extra func(r *rand.Rand) []string) Cenario {
		return Cenario{"relatórios", "relatório " + id, 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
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
	return []Cenario{
		{"autenticação", "POST /auth/login", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "POST", "/auth/login", map[string]string{"email": a.email, "senha": a.senha}
		}},
		{"painel", "GET /painel/inicial", 0, func(r *rand.Rand, a *Amostra) (string, string, any) { return "GET", "/painel/inicial", nil }},
		{"painel", "POST /painel/dados (modelo dono, 30 dias)", 12, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 30)
			return "POST", "/painel/dados", map[string]any{"de": de, "ate": ate, "comparar": "anterior", "lojas": []string{}, "widgets": a.Widgets}
		}},
		{"painel", "POST /painel/dados (modelo dono, 12 meses, ano passado)", 12, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 365)
			return "POST", "/painel/dados", map[string]any{"de": de, "ate": ate, "comparar": "ano_passado", "lojas": []string{a.Lojas[r.Intn(len(a.Lojas))]}, "widgets": a.Widgets}
		}},

		{"vendas", "GET /vendas (1ª página)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/vendas" + q("per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (período + situação)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/vendas" + q("de", de, "ate", ate, "situacao_id", escolhe(r, a.SitVenda), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (cliente)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/vendas" + q("cliente_id", escolhe(r, a.Clientes), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (vendedor + loja)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/vendas" + q("vendedor_id", escolhe(r, a.Vendedores), "loja_id", escolhe(r, a.Lojas), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (por item)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/vendas" + q("item_id", escolhe(r, a.Itens), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (busca q=)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/vendas" + q("q", escolhe(r, a.CliNomes), "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas (página funda, 2000)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/vendas" + q("page", fmt.Sprint(1500+r.Intn(500)), "per_page", "20"), nil
		}},
		{"vendas", "GET /orcamentos (período)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 90)
			return "GET", "/orcamentos" + q("de", de, "ate", ate, "per_page", "20"), nil
		}},
		{"vendas", "GET /orcamentos (vencidos)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/orcamentos" + q("vencidos", "true", "per_page", "20"), nil
		}},
		{"vendas", "GET /vendas/{id} (detalhe)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/vendas/" + escolhe(r, a.Vendas), nil
		}},
		{"vendas", "GET /vendas/comissoes", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/vendas/comissoes" + q("de", de, "ate", ate), nil
		}},

		{"cadastros", "GET /clientes (1ª página)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/clientes" + q("per_page", "25", "sort", "nome", "order", "asc"), nil
		}},
		{"cadastros", "GET /clientes (autocomplete q=)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/clientes" + q("q", escolhe(r, termosCliente), "per_page", "10"), nil
		}},
		{"cadastros", "GET /clientes (cidade + UF, ordenado)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/clientes" + q("uf", "SP", "cidade", "Campinas", "sort", "nome", "per_page", "25"), nil
		}},
		{"cadastros", "GET /clientes (situação financeira atrasado)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/clientes" + q("situacao", "atrasado", "per_page", "25"), nil
		}},
		{"cadastros", "GET /clientes (página funda)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/clientes" + q("page", fmt.Sprint(400+r.Intn(300)), "per_page", "25", "sort", "nome"), nil
		}},
		{"cadastros", "GET /clientes/resumo", 0, func(r *rand.Rand, a *Amostra) (string, string, any) { return "GET", "/clientes/resumo", nil }},
		{"cadastros", "GET /clientes/{id}", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/clientes/" + escolhe(r, a.Clientes), nil
		}},
		{"itens", "GET /itens/sugestoes (autocomplete)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/itens/sugestoes" + q("q", escolhe(r, termosItem), "limite", "20", "uso", "venda"), nil
		}},
		{"itens", "GET /produtos (1ª página)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/produtos" + q("per_page", "25", "sort", "nome"), nil
		}},
		{"itens", "GET /produtos (busca q=)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/produtos" + q("q", escolhe(r, termosItem), "per_page", "25"), nil
		}},
		{"itens", "GET /produtos (estoque abaixo do mínimo)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/produtos" + q("situacao_estoque", "abaixo_minimo", "loja_id", escolhe(r, a.Lojas), "per_page", "25"), nil
		}},
		{"itens", "GET /produtos/resumo", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/produtos/resumo" + q("loja_id", escolhe(r, a.Lojas)), nil
		}},
		{"itens", "GET /produtos/{id}/movimentacoes", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 180)
			return "GET", "/produtos/" + escolhe(r, a.Itens) + "/movimentacoes" + q("de", de, "ate", ate), nil
		}},
		{"itens", "GET /estoque/reposicao", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/estoque/reposicao" + q("loja_id", escolhe(r, a.Lojas)), nil
		}},

		{"financeiro", "GET /financeiro/contas-a-receber (1ª página)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/financeiro/contas-a-receber" + q("per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-receber (atrasadas)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/financeiro/contas-a-receber" + q("status", "atrasado", "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-receber (período, ordem por valor)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 30)
			return "GET", "/financeiro/contas-a-receber" + q("de", de, "ate", ate, "sort", "valor", "order", "desc", "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-receber (cliente)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/financeiro/contas-a-receber" + q("pessoa_id", escolhe(r, a.Clientes), "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-pagar (período)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 30)
			return "GET", "/financeiro/contas-a-pagar" + q("de", de, "ate", ate, "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-a-pagar (busca q=)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/financeiro/contas-a-pagar" + q("q", fmt.Sprint("despesa carga ", r.Intn(1000)), "per_page", "25"), nil
		}},
		{"financeiro", "GET /financeiro/contas-bancarias (saldo)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/financeiro/contas-bancarias", nil
		}},
		{"financeiro", "GET /financeiro/resumo", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/financeiro/resumo" + q("de", de, "ate", ate), nil
		}},
		{"financeiro", "GET /financeiro/fluxo-de-caixa (diário)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/financeiro/fluxo-de-caixa" + q("relatorio", "diario", "de", de, "ate", ate), nil
		}},
		{"financeiro", "GET /financeiro/dre (12 meses)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 365)
			return "GET", "/financeiro/dre" + q("buscar_por", "competencia", "de", de, "ate", ate), nil
		}},
		{"financeiro", "GET /financeiro/boletos", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/financeiro/boletos" + q("per_page", "25"), nil
		}},
		{"fiscal", "GET /fiscal/nfe (1ª página)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			return "GET", "/fiscal/nfe" + q("per_page", "25"), nil
		}},
		{"fiscal", "GET /fiscal/nfe (autorizadas, período)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			de, ate := janela(r, 60)
			return "GET", "/fiscal/nfe" + q("situacao", "autorizada", "de", de, "ate", ate, "sort", "valor", "order", "desc", "per_page", "25"), nil
		}},
		{"fiscal", "GET /fiscal/nfce (1ª página)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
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
		{"escrita", "POST /orcamentos (criar)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			n := 1 + r.Intn(4)
			itens := make([]map[string]any, n)
			for i := range itens {
				itens[i] = map[string]any{"item_id": escolhe(r, a.Itens), "quantidade": fmt.Sprint(1 + r.Intn(5))}
			}
			return "POST", "/orcamentos", map[string]any{"data": time.Now().Format("2006-01-02"), "cliente_id": escolhe(r, a.Clientes), "itens": itens, "observacoes": "carga D-09"}
		}},
		{"escrita", "POST /vendas (criar)", 0, func(r *rand.Rand, a *Amostra) (string, string, any) {
			// Preço explícito e uma parcela com o total, na primeira forma de pagamento da empresa.
			n := 1 + r.Intn(3)
			itens := make([]map[string]any, n)
			total := 0
			for i := range itens {
				q := 1 + r.Intn(5)
				total += q * 10
				itens[i] = map[string]any{"item_id": escolhe(r, a.Itens), "quantidade": fmt.Sprint(q), "valor_unit": "10.00"}
			}
			hoje := time.Now().Format("2006-01-02")
			return "POST", "/vendas", map[string]any{"data": hoje, "cliente_id": escolhe(r, a.Clientes), "itens": itens, "observacoes": "carga PERF-02",
				"parcelas": []map[string]any{{"vencimento": hoje, "valor": fmt.Sprintf("%d.00", total), "forma_id": escolhe(r, a.Formas)}}}
		}},
	}
}

// Opcoes configura uma rodada de medição. Os campos vazios assumem o padrão do `carga medir`.
type Opcoes struct {
	API, Email, Senha string
	Conc, N, Mistura  int        // simultâneas (máx. 20), requisições por cenário e na rodada mista (0 = sem rodada mista)
	Filtro, Rotulo    string     // só cenários cujo nome contém Filtro; rótulo no relatório
	Widgets           bool       // D-10: só mede cada widget do painel sozinho
	Sem               []string   // cenários cujo nome contém algum destes textos ficam de fora
	Extras            []Cenario  // cenários que dependem da preparação do chamador (ex.: NFC-e simulada)
	Orcamento         *Orcamento // nil = só mede; senão, o relatório traz o veredito e Execucao.Violacoes
}

// Execucao é o resultado de uma rodada: o relatório em Markdown e as violações do orçamento (vazio = dentro).
type Execucao struct {
	Relatorio  string
	Violacoes  []string
	Resultados []*Resultado
	Mistura    *Resultado
}

// Medir loga na API, lê uma amostra de ids reais e mede cada cenário (sozinho e numa rodada mista).
func Medir(o Opcoes) (*Execucao, error) {
	if o.Conc <= 0 {
		o.Conc = 10
	}
	if o.N <= 0 {
		o.N = 60
	}
	if o.Conc > 20 {
		return nil, fmt.Errorf("simultaneidade máxima: 20 (a máquina é compartilhada)")
	}
	if o.Email == "" {
		o.Email, o.Senha = EmailCarga, SenhaCarga
	}
	if u, err := url.Parse(o.API); err != nil || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		return nil, fmt.Errorf("recusado: a API de carga precisa ser local, não %q", o.API)
	}
	client := &http.Client{Timeout: 180 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 32}, CheckRedirect: rede.SemRedirecionar}
	a := &Amostra{base: o.API, email: o.Email, senha: o.Senha}

	var tok struct {
		Access string `json:"access_token"`
	}
	b, _ := json.Marshal(map[string]string{"email": o.Email, "senha": o.Senha})
	resp, err := client.Post(o.API+"/v1/auth/login", "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	_ = rede.LerJSON(resp.Body, maxResposta, &tok)
	resp.Body.Close()
	if tok.Access == "" {
		return nil, fmt.Errorf("login falhou (%d)", resp.StatusCode)
	}
	a.token, a.tokenEm = tok.Access, time.Now()
	if err := a.prepara(client); err != nil {
		return nil, err
	}

	if o.Widgets {
		return nil, medirWidgets(client, a)
	}
	todos := append(cenarios(), o.Extras...)
	var sel []Cenario
	for _, c := range todos {
		if (o.Filtro == "" || strings.Contains(c.Nome, o.Filtro)) && !contemAlgum(c.Nome, o.Sem) {
			sel = append(sel, c)
		}
	}
	var res []*Resultado
	for _, c := range sel {
		fmt.Fprintf(os.Stderr, "medindo %s\n", c.Nome)
		nn, aq := o.N, 3
		if c.MaxN > 0 && nn > c.MaxN {
			nn, aq = c.MaxN, 0
		}
		rr := rodar(client, a, []Cenario{c}, nn, o.Conc, aq)
		res = append(res, rr)
	}
	var mix *Resultado
	if o.Mistura > 0 {
		fmt.Fprintf(os.Stderr, "rodada mista (%d requisições, %d simultâneas)\n", o.Mistura, o.Conc)
		var leves []Cenario
		for _, c := range sel {
			if c.MaxN == 0 {
				leves = append(leves, c)
			}
		}
		mix = rodar(client, a, leves, o.Mistura, o.Conc, 0) // sem o painel: sozinho ele já leva dezenas de segundos por chamada
	}
	return relatorio(res, mix, o.Rotulo, o.N, o.Conc, o.Orcamento), nil
}

func contemAlgum(nome string, textos []string) bool {
	for _, t := range textos {
		if strings.Contains(nome, t) {
			return true
		}
	}
	return false
}

func (a *Amostra) tokenAtual(c *http.Client) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.tokenEm) > 8*time.Minute {
		a.login(c)
	}
	return a.token
}

func (a *Amostra) renova(c *http.Client) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Since(a.tokenEm) > 5*time.Second {
		a.login(c)
	}
}

// login pega um token novo (o de acesso dura 15 minutos; a medição dura mais). Chamar com a.mu preso.
func (a *Amostra) login(c *http.Client) {
	b, _ := json.Marshal(map[string]string{"email": a.email, "senha": a.senha})
	resp, err := c.Post(a.base+"/v1/auth/login", "application/json", bytes.NewReader(b))
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var tok struct {
		Access string `json:"access_token"`
	}
	if rede.LerJSON(resp.Body, maxResposta, &tok) == nil && tok.Access != "" {
		a.token, a.tokenEm = tok.Access, time.Now()
	}
}

func (a *Amostra) prepara(c *http.Client) error {
	var lojas []struct {
		ID string `json:"id"`
	}
	if err := a.get(c, "/lojas", &lojas); err != nil {
		return err
	}
	for _, l := range lojas {
		a.Lojas = append(a.Lojas, l.ID)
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
		a.Clientes = append(a.Clientes, l...)
		itsC = append(itsC, its...)
	}
	for _, it := range itsC {
		if s, ok := it["nome"].(string); ok && len(a.CliNomes) < 40 {
			p := strings.Fields(strings.ToLower(s))
			if len(p) > 1 {
				a.CliNomes = append(a.CliNomes, p[0]+" "+p[1])
			}
		}
		if s, ok := it["vendedor_id"].(string); ok {
			a.Vendedores = append(a.Vendedores, s)
		}
	}
	for _, pg := range []int{1, 100, 1000, 3000} {
		l, its, e := ids(fmt.Sprintf("/vendas?per_page=50&page=%d", pg), "id")
		if e != nil {
			return e
		}
		a.Vendas = append(a.Vendas, l...)
		itsV = append(itsV, its...)
	}
	for _, it := range itsV {
		if s, ok := it["vendedor_id"].(string); ok {
			a.Vendedores = append(a.Vendedores, s)
		}
	}
	for _, pg := range []int{1, 40, 200} {
		l, _, e := ids(fmt.Sprintf("/produtos?per_page=50&page=%d", pg), "id")
		if e != nil {
			return e
		}
		a.Itens = append(a.Itens, l...)
	}
	if l, _, e := ids("/funcionarios?per_page=20", "id"); e == nil {
		a.Vendedores = append(a.Vendedores, l...)
	}
	var formas []struct {
		ID, Tipo string
		Ativo    bool
	}
	if err := a.get(c, "/formas-pagamento", &formas); err == nil {
		for _, f := range formas {
			if f.Ativo && f.Tipo != "vale" { // a forma «vale» exige o código de um vale-compra
				a.Formas = append(a.Formas, f.ID)
			}
		}
	}
	var sits []struct{ ID, Etapa, Nome string }
	if err = a.get(c, "/situacoes-pedido", &sits); err != nil {
		return err
	}
	for _, s := range sits {
		if s.Etapa == "venda" {
			a.SitVenda = append(a.SitVenda, s.ID)
		} else {
			a.SitOrc = append(a.SitOrc, s.ID)
		}
	}
	var ini struct {
		Itens []map[string]any `json:"itens"`
	}
	if err = a.get(c, "/painel/inicial", &ini); err != nil {
		return err
	}
	for _, w := range ini.Itens { // o corpo de /painel/dados só aceita uid, tipo e opcoes
		a.Widgets = append(a.Widgets, map[string]any{"uid": w["uid"], "tipo": w["tipo"], "opcoes": w["opcoes"]})
	}
	if len(a.Clientes) == 0 || len(a.Vendas) == 0 || len(a.Itens) == 0 {
		return fmt.Errorf("Amostra vazia (clientes=%d vendas=%d itens=%d): rode `carga semear` antes", len(a.Clientes), len(a.Vendas), len(a.Itens))
	}
	if len(a.Vendedores) == 0 {
		a.Vendedores = []string{""}
	}
	fmt.Fprintf(os.Stderr, "Amostra: %d clientes, %d vendas, %d produtos, %d widgets do painel\n", len(a.Clientes), len(a.Vendas), len(a.Itens), len(a.Widgets))
	return nil
}

// rodar dispara n requisições (sorteando entre os cenários dados) com conc trabalhadores; as primeiras aquec são descartadas.
func rodar(client *http.Client, a *Amostra, cs []Cenario, n, conc, aquec int) *Resultado {
	res := &Resultado{Cenario: cs[0], status: map[int]int{}}
	if len(cs) > 1 {
		res.Cenario = Cenario{Nome: "mistura"}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	trab := make(chan int)
	do := func(r *rand.Rand, i int, medido bool) {
		c := cs[r.Intn(len(cs))]
		metodo, caminho, corpo := c.Monta(r, a)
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
			bs, _ := rede.LerCorpo(resp.Body, maxResposta) // só a mensagem do erro usa o corpo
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

func relatorio(res []*Resultado, mix *Resultado, rotulo string, n, conc int, orc *Orcamento) *Execucao {
	var sb strings.Builder
	fmt.Fprintf(&sb, "### Rodada %q: %d requisições por cenário, %d simultâneas (latências em ms; erros = HTTP >= 400 ou falha)\n\n", rotulo, n, conc)
	if orc != nil {
		sb.WriteString("| Grupo | Cenário | ok | erros | p50 | p95 | orçamento p95 | p99 | máx | veredito |\n|---|---|---:|---:|---:|---:|---:|---:|---:|---|\n")
	} else {
		sb.WriteString("| Grupo | Cenário | ok | erros | p50 | p95 | p99 | máx |\n|---|---|---:|---:|---:|---:|---:|---:|\n")
	}
	sorted := append([]*Resultado(nil), res...)
	sort.SliceStable(sorted, func(i, j int) bool { return pct(sorted[i].lat, .95) > pct(sorted[j].lat, .95) })
	ex := &Execucao{Resultados: res, Mistura: mix}
	for _, r := range sorted {
		if orc == nil {
			fmt.Fprintf(&sb, "| %s | %s | %d | %d | %s | %s | %s | %s |\n", r.Cenario.Grupo, r.Cenario.Nome, len(r.lat), r.erros,
				ms(pct(r.lat, .5)), ms(pct(r.lat, .95)), ms(pct(r.lat, .99)), ms(pct(r.lat, 1)))
			continue
		}
		v := orc.Avaliar(r.Cenario.Grupo, r.Cenario.Nome, r.amostras())
		fmt.Fprintf(&sb, "| %s | %s | %d | %d | %s | %s | %s | %s | %s | %s |\n", r.Cenario.Grupo, r.Cenario.Nome, len(r.lat), r.erros,
			ms(pct(r.lat, .5)), ms(pct(r.lat, .95)), v.Limite, ms(pct(r.lat, .99)), ms(pct(r.lat, 1)), v.Texto())
		if v.Reprovado() {
			ex.Violacoes = append(ex.Violacoes, r.Cenario.Nome+": "+v.Texto())
		}
	}
	if mix != nil {
		taxa := float64(len(mix.lat)+mix.erros) / mix.total.Seconds()
		fmt.Fprintf(&sb, "\n**Rodada mista**: %d ok, %d erros, %.1f req/s; p50 %s, p95 %s, p99 %s ms.\n", len(mix.lat), mix.erros, taxa,
			ms(pct(mix.lat, .5)), ms(pct(mix.lat, .95)), ms(pct(mix.lat, .99)))
		if orc != nil {
			v := orc.AvaliarMistura(mix.amostras())
			fmt.Fprintf(&sb, "Orçamento da mistura: p95 até %s ms, erros < 0,5%% → %s.\n", v.Limite, v.Texto())
			if v.Reprovado() {
				ex.Violacoes = append(ex.Violacoes, "rodada mista: "+v.Texto())
			}
		}
	}
	var falhas []string
	for _, r := range res {
		if r.erros > 0 {
			falhas = append(falhas, fmt.Sprintf("- %s: %d erros (ex.: `%s`)", r.Cenario.Nome, r.erros, r.amostraErr))
		}
	}
	if len(falhas) > 0 {
		sb.WriteString("\nErros:\n" + strings.Join(falhas, "\n") + "\n")
	}
	if len(ex.Violacoes) > 0 {
		sb.WriteString("\n**Acima do orçamento:**\n- " + strings.Join(ex.Violacoes, "\n- ") + "\n")
	}
	ex.Relatorio = sb.String()
	return ex
}

// medirWidgets (D-10) pede cada widget do painel sozinho, nos últimos 30 dias com comparação, e mostra a mediana de 3 chamadas:
// aponta qual widget ainda pesa depois dos resumos.
func medirWidgets(client *http.Client, a *Amostra) error {
	r := rand.New(rand.NewSource(10))
	de, ate := janela(r, 30)
	fmt.Println("| widget | mediana (ms) | status |")
	fmt.Println("|---|---:|---|")
	for _, w := range a.Widgets {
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

func (a *Amostra) postJSON(c *http.Client, path string, body, out any) error {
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
	return rede.LerJSON(resp.Body, maxResposta, out)
}
