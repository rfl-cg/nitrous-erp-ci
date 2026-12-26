package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/migrations"
)

// OE-21: custo médio por loja e histórico de reavaliação.

type fichaCusto struct {
	LojaID string `json:"loja_id"`
	Lojas  []struct {
		LojaID  string `json:"loja_id"`
		Nome    string `json:"nome"`
		Custo   string `json:"custo"`
		Proprio bool   `json:"proprio"`
		Saldo   string `json:"saldo"`
		Valor   string `json:"valor"`
	} `json:"lojas"`
	Historico []struct {
		Origem, Antes, Depois, Saldo, Motivo, Por, Descricao string
	} `json:"historico"`
	HistoricoTotal int `json:"historico_total"`
	Curva          []struct {
		Custo string `json:"custo"`
	} `json:"curva"`
	PodeReavaliar bool `json:"pode_reavaliar"`
}

func fichaDe(t *testing.T, c *client, item, loja string) fichaCusto {
	t.Helper()
	r := c.do("GET", "/v1/custos-estoque/"+item+"?loja_id="+loja, nil)
	expect(t, r, 200)
	var f fichaCusto
	r.JSON(&f)
	return f
}

// custoNa devolve o custo e se é próprio da loja.
func (f fichaCusto) custoNa(t *testing.T, loja string) (string, bool) {
	t.Helper()
	for _, l := range f.Lojas {
		if l.LojaID == loja {
			return l.Custo, l.Proprio
		}
	}
	t.Fatalf("a loja %s não está na ficha: %+v", loja, f.Lojas)
	return "", false
}

func (f fichaCusto) origens() []string {
	out := []string{}
	for _, h := range f.Historico {
		out = append(out, h.Origem)
	}
	return out
}

func mesmoNumero(t *testing.T, onde, obtido, esperado string) {
	t.Helper()
	a, err := decimal.NewFromString(obtido)
	if err != nil || !a.Equal(decimal.RequireFromString(esperado)) {
		t.Fatalf("%s: esperava %s, veio %q", onde, esperado, obtido)
	}
}

func custoGlobal(t *testing.T, c *client, item string) string {
	t.Helper()
	var p map[string]any
	c.do("GET", "/v1/produtos/"+item, nil).JSON(&p)
	return p["custo_final"].(string)
}

func regraCustoCompra(t *testing.T, c *client, regra string) {
	t.Helper()
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["custo_compra"] = regra
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
}

func comprarCusto(t *testing.T, c *client, forn, item, qtd, custo string) string {
	t.Helper()
	r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05",
		"itens": []map[string]any{{"item_id": item, "quantidade": qtd, "custo_unit": custo}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func custoDaLinha(t *testing.T, h *harness, pedido string) string {
	t.Helper()
	var custo string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT app_casas(custo_unit,4)::text FROM pedido_itens WHERE pedido_id = $1 ORDER BY ordem LIMIT 1`, pedido).Scan(&custo); err != nil {
		t.Fatal(err)
	}
	return custo
}

// Compra → compra na outra loja → transferência → venda → estorno de compra → reavaliação → devolução: o custo de cada loja
// anda sozinho, com contas conferidas à mão, e cada mudança fica no histórico.
func TestCustoPorLojaMedio(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Custo Loja Medio")
	c, cb := x.admin, x.adminB
	b := carregarBase(t, c)
	regraCustoCompra(t, c, "medio")
	r := c.do("POST", "/v1/produtos", produto(b, "Detergente", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "8"}}})) // custo final 12
	expect(t, r, 201)
	item := r.M()["id"].(string)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	r = c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Cliente Custo", "razao_social": "Cliente Custo Ltda", "documento": "11222333000181", "email": "custo@cliente.nitrous.test"})
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	vender := func(cli *client, qtd string) string {
		t.Helper()
		r := cli.do("POST", "/v1/vendas", map[string]any{"cliente_id": cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": item, "quantidade": qtd, "valor_unit": "30,00"}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}

	// antes de qualquer compra a loja usa o custo do cadastro e não tem histórico
	f := fichaDe(t, c, item, x.lojaA)
	if cu, proprio := f.custoNa(t, x.lojaA); proprio || cu != "12.0000" || f.HistoricoTotal != 0 || len(f.Curva) != 2 {
		t.Fatalf("sem compra: %v %v %+v", cu, proprio, f)
	}

	// A: 8 a 12 + 12 a 20 → (8×12 + 12×20) ÷ 20 = 16,80
	comprarCusto(t, c, forn, item, "12", "20,00")
	f = fichaDe(t, c, item, x.lojaA)
	if cu, proprio := f.custoNa(t, x.lojaA); cu != "16.8000" || !proprio {
		t.Fatalf("A depois da compra: %v %v", cu, proprio)
	}
	if h0 := f.Historico[0]; h0.Origem != "compra" || h0.Antes != "12.0000" || h0.Depois != "16.8000" || h0.Saldo != "20" || !strings.Contains(h0.Descricao, "Compra nº") {
		t.Fatalf("histórico de A: %+v", f.Historico)
	}
	mesmoNumero(t, "custo da empresa com uma loja só", custoGlobal(t, c, item), "16.8")

	// B compra 10 a 14: a loja B ainda não tem saldo, o custo dela é o da compra; A não muda
	comprarCusto(t, cb, forn, item, "10", "14,00")
	f = fichaDe(t, c, item, x.lojaB)
	if cu, proprio := f.custoNa(t, x.lojaB); cu != "14.0000" || !proprio || f.Historico[0].Antes != "16.8000" {
		t.Fatalf("B depois da compra: %v %v %+v", cu, proprio, f.Historico)
	}
	if cu, _ := f.custoNa(t, x.lojaA); cu != "16.8000" {
		t.Fatalf("a compra de B mexeu em A: %s", cu)
	}
	// o custo da empresa segue como era: média sobre o saldo das duas lojas, (20×16,8 + 10×14) ÷ 30
	mesmoNumero(t, "custo da empresa (a API mostra o custo final em centavos)", custoGlobal(t, c, item), "15.87")

	// a lista: lado a lado, com a loja ativa primeiro, a diferença em relação a ela e o valor do estoque de cada loja
	r = c.do("GET", "/v1/custos-estoque", nil)
	expect(t, r, 200)
	var lista struct {
		Lojas []struct{ ID, Nome string } `json:"lojas"`
		Items []struct {
			Nome         string `json:"nome"`
			Diferente    bool   `json:"diferente"`
			DiferencaPct string `json:"diferenca_pct"`
		} `json:"items"`
		Total  int `json:"total"`
		Resumo struct {
			ValorPorLoja []struct {
				LojaID string `json:"loja_id"`
				Valor  string `json:"valor"`
			} `json:"valor_por_loja"`
			Conferidos   int
			ComDiferenca int `json:"com_diferenca"`
		} `json:"resumo"`
	}
	r.JSON(&lista)
	if len(lista.Lojas) != 2 || lista.Lojas[0].ID != x.lojaA || lista.Total != 1 || len(lista.Items) != 1 {
		t.Fatalf("lista: %s", r.Body)
	}
	if it := lista.Items[0]; !it.Diferente || it.DiferencaPct != "-16.7" { // (14 − 16,8) ÷ 16,8
		t.Fatalf("diferença: %+v", it)
	}
	if lista.Resumo.Conferidos != 1 || lista.Resumo.ComDiferenca != 1 {
		t.Fatalf("resumo: %+v", lista.Resumo)
	}
	for _, v := range lista.Resumo.ValorPorLoja {
		want := map[string]string{x.lojaA: "336", x.lojaB: "140"}[v.LojaID] // 20 × 16,8 e 10 × 14
		mesmoNumero(t, "valor do estoque da loja", v.Valor, want)
	}
	// «só com diferença» e busca
	if n := len(c.do("GET", "/v1/custos-estoque?so_diferenca=true&q=deterg", nil).M()["items"].([]any)); n != 1 {
		t.Fatalf("só com diferença: %d", n)
	}
	if n := len(c.do("GET", "/v1/custos-estoque?q=nada-assim", nil).M()["items"].([]any)); n != 0 {
		t.Fatalf("busca sem resultado: %d", n)
	}

	// transferência de 5 de A para B leva o custo de A (16,80): B = (10×14 + 5×16,8) ÷ 15 = 14,9333; A não muda
	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.lojaA, "loja_destino_id": x.lojaB, "itens": []map[string]any{{"item_id": item, "quantidade": "5"}}})
	expect(t, r, 201)
	f = fichaDe(t, c, item, x.lojaB)
	if cu, _ := f.custoNa(t, x.lojaB); cu != "14.9333" || f.Historico[0].Origem != "transferencia" || f.Historico[0].Antes != "14.0000" {
		t.Fatalf("B depois da transferência: %v %+v", cu, f.Historico[0])
	}
	if cu, _ := f.custoNa(t, x.lojaA); cu != "16.8000" {
		t.Fatalf("a transferência mexeu no custo de A (origem): %s", cu)
	}
	var custoTransf string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT app_casas(custo_unit,4)::text FROM transferencia_itens WHERE transferencia_id = $1`, r.M()["id"]).Scan(&custoTransf); err != nil {
		t.Fatal(err)
	}
	mesmoNumero(t, "custo da linha da transferência", custoTransf, "16.8")

	// venda em B: a linha grava o custo da loja que vendeu (14,9333), não o da empresa nem o de A
	v1 := vender(cb, "3")
	if got := custoDaLinha(t, h, v1); got != "14.9333" {
		t.Fatalf("custo gravado na venda de B: %s", got)
	}
	if s := saldo(t, c, x.lojaB, item); s != "12" {
		t.Fatalf("saldo de B depois da venda: %s", s)
	}

	// compra de 8 a 20 em B: (12×14,9333 + 8×20) ÷ 20 = 16,96; excluir a compra desfaz o médio: volta a 14,9333
	p3 := comprarCusto(t, cb, forn, item, "8", "20,00")
	if cu, _ := fichaDe(t, c, item, x.lojaB).custoNa(t, x.lojaB); cu != "16.9600" {
		t.Fatalf("B com a 3ª compra: %s", cu)
	}
	expect(t, cb.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{p3}}), 200)
	f = fichaDe(t, c, item, x.lojaB)
	if cu, _ := f.custoNa(t, x.lojaB); cu != "14.9333" || f.Historico[0].Origem != "estorno_compra" {
		t.Fatalf("B depois do estorno: %s %+v", cu, f.Historico[0])
	}

	// reavaliação manual de B: 15,50, com motivo; o valor do estoque de B muda em 12 × (15,5 − 14,9333) = 6,80
	r = cb.do("POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": item, "loja_id": x.lojaB, "custo": "15,50", "motivo": "Correção da nota 905 (frete rateado)"})
	expect(t, r, 201)
	rv := r.M()
	if rv["custo_antes"] != "14.9333" || rv["custo_depois"] != "15.5000" || rv["saldo"] != "12" || rv["variacao_valor"] != "6.80" {
		t.Fatalf("reavaliação: %v", rv)
	}
	if got := custoDaLinha(t, h, v1); got != "14.9333" {
		t.Fatalf("a venda já feita mudou de custo: %s", got)
	}

	// devolução de 1 da venda: volta pelo custo da venda (14,9333) e entra no médio de B: (12×15,5 + 14,9333) ÷ 13 = 15,4564
	r = cb.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v1, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	expect(t, r, 201)
	f = fichaDe(t, c, item, x.lojaB)
	if cu, _ := f.custoNa(t, x.lojaB); cu != "15.4564" {
		t.Fatalf("B depois da devolução: %s", cu)
	}
	// venda nova usa o custo vigente
	v2 := vender(cb, "1")
	if got := custoDaLinha(t, h, v2); got != "15.4564" {
		t.Fatalf("custo gravado na venda nova: %s", got)
	}
	// perda e ajuste saem e entram pelo custo vigente da loja e não mexem no médio
	antes := fichaDe(t, c, item, x.lojaB).HistoricoTotal
	expect(t, cb.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}}), 201)
	expect(t, cb.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}}), 201)
	var custoMov string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT app_casas(custo_unit,4)::text FROM estoque_movimentos WHERE item_id = $1 AND loja_id = $2 AND origem = 'ajuste' ORDER BY created_at DESC LIMIT 1`, item, x.lojaB).Scan(&custoMov); err != nil {
		t.Fatal(err)
	}
	mesmoNumero(t, "custo do movimento de ajuste", custoMov, "15.4564")
	f = fichaDe(t, c, item, x.lojaB)
	if f.HistoricoTotal != antes {
		t.Fatalf("ajuste mexeu no médio: %d → %d", antes, f.HistoricoTotal)
	}
	want := []string{"devolucao", "reavaliacao", "estorno_compra", "compra", "transferencia", "compra"}
	if got := f.origens(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("histórico de B: %v", got)
	}
	if h := f.Historico[1]; h.Motivo != "Correção da nota 905 (frete rateado)" || !strings.HasPrefix(h.Por, "Admin") {
		t.Fatalf("a reavaliação guarda motivo e autor: %+v", h)
	}
	fa := fichaDe(t, c, item, x.lojaA)
	if got := fa.origens(); strings.Join(got, ",") != "compra" {
		t.Fatalf("histórico de A: %v", got)
	}

	// valor do estoque por loja no relatório de Estoque: cada loja pelo próprio custo
	g := gerarRel(t, c, "/v1/relatorios/estoque?loja_id="+x.lojaB+"&colunas=nome,estoque,custo_unit,custo_total")
	m := g.mapas()[0]
	mesmoNumero(t, "custo total de B no relatório", m["custo_total"], "185.48") // 12 × 15,4564
	mesmoNumero(t, "custo unitário de B no relatório", m["custo_unit"], "15.46")
	g = gerarRel(t, c, "/v1/relatorios/estoque?loja_id="+x.lojaA+"&colunas=nome,estoque,custo_unit,custo_total")
	m = g.mapas()[0]
	mesmoNumero(t, "custo total de A no relatório", m["custo_total"], "252") // 15 × 16,8
	mesmoNumero(t, "custo unitário de A no relatório", m["custo_unit"], "16.8")
}

// Com uma loja só, o custo da loja é o mesmo da empresa depois de qualquer sequência; e com a regra padrão (não atualizar) nada muda.
func TestCustoLojaUnicaIgualAoGlobal(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Custo Loja Unica")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz", nil))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Feijão", nil))
	expect(t, r, 201)
	feijao := r.M()["id"].(string)

	// padrão: não atualizar. A compra não mexe em custo nenhum; a loja segue no custo do cadastro, sem histórico
	comprarCusto(t, c, forn, item, "10", "20,00")
	f := fichaDe(t, c, item, b.loja)
	if cu, proprio := f.custoNa(t, b.loja); cu != "12.0000" || proprio || f.HistoricoTotal != 0 {
		t.Fatalf("regra padrão: %v %v %d", cu, proprio, f.HistoricoTotal)
	}
	mesmoNumero(t, "custo do cadastro", custoGlobal(t, c, item), "12")

	// médio: a loja acompanha o da empresa, compra a compra e depois de cada estorno
	regraCustoCompra(t, c, "medio")
	compras := []string{}
	for _, cp := range [][2]string{{"8", "20,00"}, {"5", "9,50"}, {"7", "31,25"}} {
		compras = append(compras, comprarCusto(t, c, forn, item, cp[0], cp[1]))
		cu, _ := fichaDe(t, c, item, b.loja).custoNa(t, b.loja)
		mesmoNumero(t, "custo da loja = custo da empresa", decimal.RequireFromString(cu).Round(2).String(), custoGlobal(t, c, item))
	}
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{compras[1]}}), 200)
	cu, _ := fichaDe(t, c, item, b.loja).custoNa(t, b.loja)
	mesmoNumero(t, "depois do estorno", decimal.RequireFromString(cu).Round(2).String(), custoGlobal(t, c, item))

	// último: o custo da loja é o da última compra
	regraCustoCompra(t, c, "ultimo")
	comprarCusto(t, c, forn, feijao, "3", "7,77")
	cu, proprio := fichaDe(t, c, feijao, b.loja).custoNa(t, b.loja)
	if cu != "7.7700" || !proprio {
		t.Fatalf("regra último: %s %v", cu, proprio)
	}
	mesmoNumero(t, "regra último, custo da empresa", custoGlobal(t, c, feijao), "7.77")
}

// Permissões: ver custo por loja exige relatorios.custos.ver (S-08); reavaliar exige estoque.custo.reavaliar, motivo e custo
// não negativo; respeita o fechamento do estoque, deixa auditoria e vale pelo MCP (sem custos para a chave).
func TestReavaliacaoCustoPermissoesEFechamento(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Reavaliacao Custo")
	c := x.admin
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Sabão", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "10"}}})) // custo 12
	expect(t, r, 201)
	item := r.M()["id"].(string)
	reav := func(cli *client, loja, custo, motivo string) resp {
		return cli.do("POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": item, "loja_id": loja, "custo": custo, "motivo": motivo})
	}

	// validação
	expect(t, reav(c, x.lojaA, "-3", "motivo"), 422) // zero vale (TestCustoLojaBordas); negativo não
	expect(t, reav(c, x.lojaA, "abc", "motivo"), 422)
	expect(t, reav(c, x.lojaA, "9", "   "), 422)
	expect(t, reav(c, x.lojaA, "9", ""), 422)
	r = reav(c, x.lojaA, "9,10", "Renegociado")
	expect(t, r, 201)
	if r.M()["custo_antes"] != "12.0000" || r.M()["custo_depois"] != "9.1000" || r.M()["variacao_valor"] != "-29.00" {
		t.Fatalf("reavaliação: %v", r.M())
	}
	if r := reav(c, x.lojaA, "9,10", "De novo"); r.Status != 422 || !strings.Contains(string(r.Body), "9.10") { // o custo já é esse (quem vê custos lê o valor)
		t.Fatalf("mesmo custo: %d %s", r.Status, r.Body)
	}
	// a loja B não mudou; o custo da empresa também não
	if cu, proprio := fichaDe(t, c, item, x.lojaB).custoNa(t, x.lojaB); cu != "12.0000" || proprio {
		t.Fatalf("B: %s %v", cu, proprio)
	}
	mesmoNumero(t, "custo do cadastro", custoGlobal(t, c, item), "12")
	// reavaliar uma loja a que o produto ainda não chegou cria o saldo zerado dela
	r = reav(c, x.lojaB, "11", "Preço de reposição")
	expect(t, r, 201)
	if r.M()["saldo"] != "0" || r.M()["variacao_valor"] != "0.00" {
		t.Fatalf("loja sem saldo: %v", r.M())
	}

	// mudar o custo no cadastro do produto leva o valor novo às lojas que já têm custo próprio (como era antes do custo por loja);
	// reenviar o mesmo custo não muda nada
	editar := func(custo string) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/produtos/"+item, produto(b, "Sabão", map[string]any{"custo": custo, "despesas_acessorias": "0",
			"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "10"}, {"loja_id": x.lojaB, "minimo": "0", "maximo": "0", "atual": "0"}}})), 200)
	}
	editar("20,00")
	for _, loja := range []string{x.lojaA, x.lojaB} {
		f := fichaDe(t, c, item, loja)
		if cu, proprio := f.custoNa(t, loja); cu != "20.0000" || !proprio || f.Historico[0].Origem != "reavaliacao" || f.Historico[0].Motivo != "Custo alterado no cadastro do produto" {
			t.Fatalf("cadastro → loja %s: %s %v %+v", loja, cu, proprio, f.Historico[0])
		}
	}
	antesTotal := fichaDe(t, c, item, x.lojaA).HistoricoTotal
	editar("20,00")
	if n := fichaDe(t, c, item, x.lojaA).HistoricoTotal; n != antesTotal {
		t.Fatalf("salvar o produto sem mudar o custo mexeu no histórico: %d → %d", antesTotal, n)
	}

	// quem pode o quê
	verCusto := usuarioComLojas(t, h, c, "Só ver custo", []string{"relatorios.custos.ver", "itens.produtos.ver"}, []string{x.lojaA, x.lojaB})
	soReavaliar := usuarioComLojas(t, h, c, "Só reavaliar", []string{"estoque.custo.reavaliar", "itens.produtos.ver"}, []string{x.lojaA, x.lojaB})
	nenhum := usuarioComLojas(t, h, c, "Sem custo", []string{"itens.produtos.ver", "estoque.movimentacoes.ver"}, []string{x.lojaA, x.lojaB})
	soA := usuarioComLojas(t, h, c, "Reavalia só A", []string{"estoque.custo.reavaliar", "relatorios.custos.ver"}, []string{x.lojaA})
	for nome, u := range map[string]*client{"só reavaliar": soReavaliar, "nenhum": nenhum} {
		expect(t, u.do("GET", "/v1/custos-estoque", nil), 403)
		expect(t, u.do("GET", "/v1/custos-estoque/"+item, nil), 403)
		if nome == "nenhum" {
			expect(t, reav(u, x.lojaA, "5", "sem permissão"), 403)
		}
	}
	expect(t, verCusto.do("GET", "/v1/custos-estoque", nil), 200)
	expect(t, verCusto.do("GET", "/v1/custos-estoque/"+item, nil), 200)
	expect(t, reav(verCusto, x.lojaA, "5", "sem permissão de reavaliar"), 403)
	// quem só reavaliar não recebe o custo de antes nem o efeito no valor (S-08)
	r = reav(soReavaliar, x.lojaA, "8", "Ajuste do comprador")
	expect(t, r, 201)
	if r.M()["custo_antes"] != "" || r.M()["variacao_valor"] != "" || r.M()["saldo"] != "" || r.M()["custo_depois"] != "8.0000" {
		t.Fatalf("S-08: %v", r.M())
	}
	// o mesmo custo outra vez: quem não vê custos recebe a recusa sem o valor (S-08)
	if r := reav(soReavaliar, x.lojaA, "8", "De novo"); r.Status != 422 || strings.Contains(string(r.Body), "8.00") || strings.Contains(string(r.Body), "8,00") {
		t.Fatalf("a recusa não pode vazar o custo: %d %s", r.Status, r.Body)
	}
	// loja sem acesso
	ehProblema403(t, reav(soA, x.lojaB, "5", "outra loja"), "reavaliar em loja sem acesso")
	ehProblema403(t, soA.do("GET", "/v1/custos-estoque/"+item+"?loja_id="+x.lojaB, nil), "ficha de loja sem acesso")
	var lista struct {
		Lojas []struct{ ID string } `json:"lojas"`
	}
	soA.do("GET", "/v1/custos-estoque", nil).JSON(&lista)
	if len(lista.Lojas) != 1 || lista.Lojas[0].ID != x.lojaA {
		t.Fatalf("o usuário da loja A só vê a loja A: %+v", lista.Lojas)
	}

	// auditoria
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'custo_loja' AND entidade_id = $1 AND acao = 'reavaliado'`, item).Scan(&n); err != nil || n != 3 {
		t.Fatalf("auditoria da reavaliação: %d %v", n, err)
	}

	// fechamento do estoque: a reavaliação de hoje é recusada
	var est struct{ Hoje string }
	c.do("GET", "/v1/config/fechamento", nil).JSON(&est)
	fecharArea(t, c, "estoque", est.Hoje)
	expect(t, reav(c, x.lojaA, "7", "com o estoque fechado"), 409)
	fecharArea(t, c, "estoque", "")

	// MCP: a chave de escrita reavalia (sem ver custos); a leitura de custos é recusada (S-08)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "reavaliar_custo_produto", Arguments: map[string]any{"item_id": item, "loja_id": x.lojaA, "custo": "6,50", "motivo": "Pelo agente"}})
	if err != nil || res.IsError {
		t.Fatalf("reavaliar_custo_produto: %v %v", err, textoMCP(res))
	}
	if strings.Contains(textoMCP(res), "8.0000") || !strings.Contains(textoMCP(res), "6.5000") {
		t.Fatalf("o MCP não mostra o custo de antes: %s", textoMCP(res))
	}
	for _, f := range []struct {
		nome string
		args map[string]any
	}{{"listar_custos_por_loja", map[string]any{}}, {"ver_custo_produto", map[string]any{"produto_id": item}}} {
		res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: f.nome, Arguments: f.args})
		if err == nil && !res.IsError {
			t.Fatalf("%s: a chave de API não vê custos (S-08): %s", f.nome, textoMCP(res))
		}
	}
	if cu, _ := fichaDe(t, c, item, x.lojaA).custoNa(t, x.lojaA); cu != "6.5000" {
		t.Fatalf("custo depois do MCP: %s", cu)
	}
}

// Bordas do custo por loja: saldo negativo ou zero na entrada, estorno de compra sem saldo restante, transferência para destino
// sem custo próprio, alinhamento ao cadastro com custos diferentes por loja e reavaliação para zero.
func TestCustoLojaBordas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Custo Loja Bordas")
	c, cb := x.admin, x.adminB
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	novo := func(nome, atualA, atualB string) string {
		t.Helper()
		r := c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": atualA}, {"loja_id": x.lojaB, "minimo": "0", "maximo": "0", "atual": atualB}}})) // custo final 12
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	reav := func(cli *client, item, loja, custo string) resp {
		return cli.do("POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": item, "loja_id": loja, "custo": custo, "motivo": "teste"})
	}
	saida := func(cli *client, item, qtd string) {
		t.Helper()
		expect(t, cli.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": qtd}}}), 201)
	}

	// 1. entrada com saldo negativo ou zero antes: o custo é o da entrada, sem misturar com o saldo que não existe
	regraCustoCompra(t, c, "medio")
	neg := novo("Saldo negativo", "0", "0")
	saida(c, neg, "3") // A fica com −3 (a empresa permite estoque negativo por padrão)
	if s := saldo(t, c, x.lojaA, neg); s != "-3" {
		t.Fatalf("saldo de A: %s", s)
	}
	comprarCusto(t, c, forn, neg, "5", "20,00") // saldo −3 → 2: o custo é o da compra
	if cu, proprio := fichaDe(t, c, neg, x.lojaA).custoNa(t, x.lojaA); cu != "20.0000" || !proprio {
		t.Fatalf("entrada sobre saldo negativo: %s %v", cu, proprio)
	}
	comprarCusto(t, cb, forn, neg, "4", "15,00") // B tinha saldo 0: também o custo da compra
	if cu, _ := fichaDe(t, c, neg, x.lojaB).custoNa(t, x.lojaB); cu != "15.0000" {
		t.Fatalf("entrada sobre saldo zero: %s", cu)
	}

	// 2. estorno de compra sem saldo restante: o custo fica como está, sem linha nova no histórico
	rev := novo("Estorno sem saldo", "0", "0")
	compra := comprarCusto(t, cb, forn, rev, "5", "20,00")
	saida(cb, rev, "5") // B fica com 0
	antes := fichaDe(t, c, rev, x.lojaB).HistoricoTotal
	expect(t, cb.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{compra}}), 200)
	if s := saldo(t, c, x.lojaB, rev); s != "-5" {
		t.Fatalf("saldo de B depois do estorno: %s", s)
	}
	f := fichaDe(t, c, rev, x.lojaB)
	if cu, proprio := f.custoNa(t, x.lojaB); cu != "20.0000" || !proprio || f.HistoricoTotal != antes {
		t.Fatalf("estorno sem saldo restante: %s %v %d→%d", cu, proprio, antes, f.HistoricoTotal)
	}

	// 3. transferência para um destino sem custo próprio leva o custo da origem, mesmo com a regra «não atualizar»
	regraCustoCompra(t, c, "nao_atualizar")
	tr := novo("Transferência", "4", "2")
	expect(t, reav(c, tr, x.lojaA, "18"), 201) // A: 18; B segue no cadastro (12)
	if _, proprio := fichaDe(t, c, tr, x.lojaB).custoNa(t, x.lojaB); proprio {
		t.Fatal("B não devia ter custo próprio")
	}
	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.lojaA, "loja_destino_id": x.lojaB, "itens": []map[string]any{{"item_id": tr, "quantidade": "2"}}}), 201)
	f = fichaDe(t, c, tr, x.lojaB)
	if cu, proprio := f.custoNa(t, x.lojaB); cu != "15.0000" || !proprio || f.Historico[0].Origem != "transferencia" || f.Historico[0].Antes != "12.0000" { // (2×12 + 2×18) ÷ 4
		t.Fatalf("destino sem custo próprio: %s %v %+v", cu, proprio, f.Historico)
	}
	// sem custo próprio na origem também, nada muda e nada entra no histórico
	sem := novo("Transferência sem custo próprio", "4", "2")
	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.lojaA, "loja_destino_id": x.lojaB, "itens": []map[string]any{{"item_id": sem, "quantidade": "2"}}}), 201)
	f = fichaDe(t, c, sem, x.lojaB)
	if cu, proprio := f.custoNa(t, x.lojaB); cu != "12.0000" || proprio || f.HistoricoTotal != 0 {
		t.Fatalf("transferência sem custo próprio: %s %v %d", cu, proprio, f.HistoricoTotal)
	}

	// 4. custo editado no cadastro com custo diferente em cada loja: cada uma vai para o valor novo, com o «antes» dela
	al := novo("Alinhar ao cadastro", "5", "5")
	expect(t, reav(c, al, x.lojaA, "18"), 201)
	expect(t, reav(c, al, x.lojaB, "15"), 201)
	expect(t, c.do("PUT", "/v1/produtos/"+al, produto(b, "Alinhar ao cadastro", map[string]any{"custo": "20,00", "despesas_acessorias": "0",
		"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "5"}, {"loja_id": x.lojaB, "minimo": "0", "maximo": "0", "atual": "5"}}})), 200)
	for loja, antes := range map[string]string{x.lojaA: "18.0000", x.lojaB: "15.0000"} {
		f := fichaDe(t, c, al, loja)
		h0 := f.Historico[0]
		if cu, proprio := f.custoNa(t, loja); cu != "20.0000" || !proprio || h0.Origem != "reavaliacao" || h0.Antes != antes || h0.Depois != "20.0000" || h0.Motivo != "Custo alterado no cadastro do produto" || h0.Saldo != "5" {
			t.Fatalf("loja %s depois da edição do cadastro: %s %v %+v", loja, cu, proprio, h0)
		}
	}

	// 5. reavaliar para zero vale (bonificação); repetir o zero é recusado, e a recusa só traz o valor para quem vê custos
	zero := novo("Custo zero", "3", "0")
	r := reav(c, zero, x.lojaA, "0")
	expect(t, r, 201)
	if r.M()["custo_antes"] != "12.0000" || r.M()["custo_depois"] != "0.0000" || r.M()["variacao_valor"] != "-36.00" {
		t.Fatalf("reavaliação para zero: %v", r.M())
	}
	if cu, proprio := fichaDe(t, c, zero, x.lojaA).custoNa(t, x.lojaA); cu != "0.0000" || !proprio {
		t.Fatalf("custo zero: %s %v", cu, proprio)
	}
	expect(t, reav(c, zero, x.lojaA, "0"), 422)
	expect(t, reav(c, zero, x.lojaA, "-0,01"), 422)
}

// Custo inicial (0129): quem já tinha custo médio da empresa leva para as lojas o custo EFETIVO do cadastro (o que vendas e relatórios
// leem hoje, mesmo com o custo_medio defasado); sem retroativo; rodar de novo não muda nada.
func TestCustoLojaCustoInicial(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Custo Inicial")
	c := x.admin
	b := carregarBase(t, c)
	criar := func(nome string) string {
		r := c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "4"}, {"loja_id": x.lojaB, "minimo": "0", "maximo": "0", "atual": "6"}}}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	comMedio, semMedio, comDespesas := criar("Com médio"), criar("Sem médio"), criar("Com despesas")
	// custo_medio defasado (diferente do custo efetivo do cadastro, 12): a loja começa com 12, não com 15,25
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET custo_medio = 15.2500 WHERE id = $1`, comMedio); err != nil {
		t.Fatal(err)
	}
	// custo efetivo = custo + despesas acessórias + outras despesas = 10 + 1,5 + 0,25 = 11,75
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET custo = 10, despesas_acessorias = 1.5, outras_despesas = 0.25, custo_medio = 99 WHERE id = $1`, comDespesas); err != nil {
		t.Fatal(err)
	}
	efetivo := func(item string) string {
		var v string
		if err := h.db.Sys.QueryRow(ctx, `SELECT (custo + despesas_acessorias + outras_despesas)::text FROM itens WHERE id = $1`, item).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	sql, err := migrations.FS.ReadFile("0129_custo_por_loja_inicial.sql")
	if err != nil {
		t.Fatal(err)
	}
	up := strings.SplitN(strings.SplitN(string(sql), "-- +goose Up", 2)[1], "-- +goose Down", 2)[0]
	for i := 0; i < 2; i++ { // a segunda vez não muda nada
		if _, err := h.db.Sys.Exec(ctx, up); err != nil {
			t.Fatal(err)
		}
		f := fichaDe(t, c, comMedio, x.lojaA)
		for _, loja := range []string{x.lojaA, x.lojaB} {
			if cu, proprio := f.custoNa(t, loja); cu != "12.0000" || !proprio {
				t.Fatalf("rodada %d, com médio, loja %s: %s %v", i, loja, cu, proprio)
			}
		}
		if f.HistoricoTotal != 1 || f.Historico[0].Origem != "inicial" || f.Historico[0].Antes != "" || f.Historico[0].Depois != "12.0000" {
			t.Fatalf("rodada %d, histórico: %+v", i, f.Historico)
		}
		mesmoNumero(t, "nenhum número muda: custo da loja = custo efetivo do cadastro", f.Lojas[0].Custo, efetivo(comMedio))
		fd := fichaDe(t, c, comDespesas, x.lojaB)
		if cu, proprio := fd.custoNa(t, x.lojaB); cu != "11.7500" || !proprio || fd.HistoricoTotal != 1 {
			t.Fatalf("rodada %d, com despesas: %s %v %d", i, cu, proprio, fd.HistoricoTotal)
		}
		f = fichaDe(t, c, semMedio, x.lojaA)
		if cu, proprio := f.custoNa(t, x.lojaA); cu != "12.0000" || proprio || f.HistoricoTotal != 0 {
			t.Fatalf("rodada %d, sem médio: %s %v %d", i, cu, proprio, f.HistoricoTotal)
		}
	}
	// sem retroativo: a próxima compra de A parte do custo levado, e não mexe em B
	regraCustoCompra(t, c, "medio")
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	comprarCusto(t, c, forn, comMedio, "4", "25,25") // A: (4×12 + 4×25,25) ÷ 8 = 18,625
	f := fichaDe(t, c, comMedio, x.lojaA)
	if cu, _ := f.custoNa(t, x.lojaA); cu != "18.6250" {
		t.Fatalf("A depois da compra: %s", cu)
	}
	if cu, _ := f.custoNa(t, x.lojaB); cu != "12.0000" {
		t.Fatalf("B depois da compra de A: %s", cu)
	}
}

// Uma empresa não vê nem mexe no custo nem no histórico da outra.
func TestIsolamentoCustoLoja(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Custo Isolamento A")
	o, _ := h.empresa("Custo Isolamento B")
	ba := carregarBase(t, a)
	r := a.do("POST", "/v1/produtos", produto(ba, "Só da A", nil))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	expect(t, a.do("POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": item, "loja_id": ba.loja, "custo": "9", "motivo": "teste"}), 201)
	if n := len(o.do("GET", "/v1/custos-estoque", nil).M()["items"].([]any)); n != 0 {
		t.Fatalf("a outra empresa vê %d produtos", n)
	}
	expect(t, o.do("GET", "/v1/custos-estoque/"+item, nil), 404)
	bb := carregarBase(t, o)
	if r := o.do("POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": item, "loja_id": bb.loja, "custo": "1", "motivo": "invasão"}); r.Status != 422 && r.Status != 404 {
		t.Fatalf("a outra empresa reavaliou o produto da A: %d %s", r.Status, r.Body)
	}
	if r := o.do("POST", "/v1/custos-estoque/reavaliacoes", map[string]any{"item_id": item, "loja_id": ba.loja, "custo": "1", "motivo": "invasão"}); r.Status != 403 && r.Status != 422 && r.Status != 404 {
		t.Fatalf("a outra empresa reavaliou na loja da A: %d %s", r.Status, r.Body)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM custo_historico WHERE item_id = $1`, item).Scan(&n); err != nil || n != 1 {
		t.Fatalf("histórico da A: %d %v", n, err)
	}
	if cu, _ := fichaDe(t, a, item, ba.loja).custoNa(t, ba.loja); cu != "9.0000" {
		t.Fatalf("custo da A mudou: %s", cu)
	}
}
