package app_test

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/vendas"
)

// PERF-03: estes testes foram escritos e passaram no caminho antigo (venda por venda) antes da leitura em lote. São a prova de
// que a troca não mudou nenhum centavo.

// vendaDeComissao cria uma venda concretizada do vendedor na data.
func vendaDeComissao(t *testing.T, c *client, f comFix, vendedor, data string, itens []map[string]any, extra map[string]any) string {
	t.Helper()
	in := map[string]any{"cliente_id": f.cliente, "vendedor_id": vendedor, "data": data, "situacao_id": f.sitVen["Concretizada"], "itens": itens}
	maps.Copy(in, extra)
	r := c.do("POST", "/v1/vendas", in)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// parcelasBoleto monta as parcelas do pedido (vencimento, valor).
func parcelasBoleto(t *testing.T, c *client, pares ...string) map[string]any {
	t.Helper()
	boleto := formasPorTipo(t, c)["boleto"]
	ps := []map[string]any{}
	for i := 0; i < len(pares); i += 2 {
		ps = append(ps, map[string]any{"vencimento": pares[i], "valor": pares[i+1], "forma_id": boleto})
	}
	out := map[string]any{"parcelas": ps}
	if len(ps) > 1 {
		out["condicao"] = "parcelado"
	}
	return out
}

func baixarEm(t *testing.T, c *client, venda string, parcela int, data, valor string) {
	t.Helper()
	for _, x := range contasDaOrigem(t, c, "receber", "venda", venda) {
		if x["parcela"] == float64(parcela) {
			expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+x["id"].(string)+"/baixas", map[string]any{"data": data, "valor": valor}), 200)
			return
		}
	}
	t.Fatalf("a venda não tem a parcela %d", parcela)
}

// devolverEm devolve a quantidade da linha e leva a devolução para o dia pedido (a API só registra hoje).
func devolverEm(t *testing.T, h *harness, c *client, venda string, ordem int, qtd, dia string) {
	t.Helper()
	r := c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": ordem, "quantidade": qtd}}})
	expect(t, r, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE devolucoes SET created_at = ($2::text || ' 12:00:00-03')::timestamptz WHERE id = $1`, r.M()["id"], dia); err != nil {
		t.Fatal(err)
	}
}

// Item sem percentual próprio vendido por dois vendedores: cada linha usa o percentual do seu vendedor.
func TestComissoesItemSemPercentualDoisVendedores(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Item Dois")
	f := montarComissoes(t, h, c)
	serv := []map[string]any{{"item_id": f.servico, "quantidade": "1"}}
	vendaDeComissao(t, c, f, f.ana, "2020-05-05", serv, nil)
	v := vendaDeComissao(t, c, f, f.bruno, "2020-05-06", serv, parcelasBoleto(t, c, "2020-05-07", "250,00"))
	baixarEm(t, c, v, 1, "2020-05-07", "250,00")

	rel := c.do("GET", "/v1/vendas/comissoes?de=2020-05-01&ate=2020-05-31", nil).M()
	ana, bruno := comissaoDe(t, rel, "Ana Lima"), comissaoDe(t, rel, "Bruno Reis")
	if ana["base"] != "250.00" || ana["comissao"] != "8.75" { // 3,5%
		t.Fatalf("Ana: %v", ana)
	}
	if bruno["base"] != "250.00" || bruno["comissao"] != "25.00" { // 10%
		t.Fatalf("Bruno: %v", bruno)
	}
	if rel["total_comissao"] != "33.75" {
		t.Fatalf("total: %v", rel["total_comissao"])
	}
}

// Venda anterior ao período com baixa e devolução exatamente no primeiro e no último dia.
func TestComissoesBaixaEDevolucaoNasBordasDoPeriodo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Bordas")
	f := montarComissoes(t, h, c)
	serv := func(q string) []map[string]any { return []map[string]any{{"item_id": f.servico, "quantidade": q}} }
	p := vendaDeComissao(t, c, f, f.bruno, "2020-04-10", serv("1"), parcelasBoleto(t, c, "2020-05-01", "100,00", "2020-05-31", "150,00"))
	baixarEm(t, c, p, 1, "2020-05-01", "100,00")
	baixarEm(t, c, p, 2, "2020-05-31", "150,00")
	d := vendaDeComissao(t, c, f, f.ana, "2020-04-11", serv("2"), nil)
	devolverEm(t, h, c, d, 1, "1", "2020-05-01")
	devolverEm(t, h, c, d, 1, "0,5", "2020-05-31")

	conferir := func(de, ate string, recebido, base, com, devBase, devCom, total, abatido string) {
		t.Helper()
		rel := c.do("GET", "/v1/vendas/comissoes?de="+de+"&ate="+ate, nil).M()
		bruno, ana := comissaoDe(t, rel, "Bruno Reis"), comissaoDe(t, rel, "Ana Lima")
		vs := bruno["vendas"].([]any)
		if len(vs) != 1 || vs[0].(map[string]any)["recebido"] != recebido || bruno["base"] != base || bruno["comissao"] != com {
			t.Fatalf("%s..%s Bruno: %v", de, ate, bruno)
		}
		if len(ana["vendas"].([]any)) != 0 || ana["base"] != devBase || ana["comissao"] != devCom || ana["abatido"] != abatido || rel["total_comissao"] != total {
			t.Fatalf("%s..%s Ana: %v (total %v)", de, ate, ana, rel["total_comissao"])
		}
	}
	// 500 a 3,5% = 17,50; devolve 250 (−8,75) e depois 125 (4,375 arredonda para 4,38: −4,37).
	conferir("2020-05-01", "2020-05-31", "250.00", "250.00", "25.00", "-375.00", "-13.12", "11.88", "13.12")
	conferir("2020-05-01", "2020-05-01", "100.00", "100.00", "10.00", "-250.00", "-8.75", "1.25", "8.75")
	conferir("2020-05-31", "2020-05-31", "150.00", "150.00", "15.00", "-125.00", "-4.37", "10.63", "4.37")
	rel := c.do("GET", "/v1/vendas/comissoes?de=2020-05-02&ate=2020-05-30", nil).M()
	if len(rel["vendedores"].([]any)) != 0 || rel["total_comissao"] != "0.00" {
		t.Fatalf("entre as bordas não há nada: %v", rel)
	}
}

// Devolução de março na V5 (10%, ao receber, 100 em março e 150 em abril) consultando só abril. Pela regra: na devolução de
// meia unidade (125) havia 250 lançado e 100 recebido, fração 0,4, então valem 125 × 0,4 = 50; a baixa de abril completa a
// fração 1, então valem 125. Abril = 125 − 50 = 75,00 de base e 7,50 de comissão. A devolução fica em março.
func TestComissoesAbrilDepoisDeDevolucaoEmMarco(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Abril")
	f := montarComissoes(t, h, c)
	devolverEm(t, h, c, f.v5, 1, "0,5", "2020-03-20")

	b := comissaoDe(t, c.do("GET", "/v1/vendas/comissoes?de=2020-04-01&ate=2020-04-30", nil).M(), "Bruno Reis")
	vs := b["vendas"].([]any)
	if len(vs) != 1 || vs[0].(map[string]any)["recebido"] != "150.00" || b["base"] != "75.00" || b["comissao"] != "7.50" || len(b["devolucoes"].([]any)) != 0 {
		t.Fatalf("abril: %v", b)
	}
	b = comissaoDe(t, c.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-03-31", nil).M(), "Bruno Reis")
	ds := b["devolucoes"].([]any)
	if b["base"] != "50.00" || b["comissao"] != "5.00" || len(ds) != 1 || ds[0].(map[string]any)["base"] != "-50.00" || ds[0].(map[string]any)["comissao"] != "-5.00" {
		t.Fatalf("março: %v", b)
	}
}

var reUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// montarGoldenComissoes acrescenta ao cenário: três vendedores (dois ao receber), item com percentual próprio, duas lojas,
// desconto e frete, linhas repetidas, baixas parciais e estornada, devoluções antes, entre e depois das baixas.
func montarGoldenComissoes(t *testing.T, h *harness, c *client) (comFix, map[string]string) {
	t.Helper()
	f := montarComissoes(t, h, c)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Carla Souza", "lojas": []string{f.loja}, "comissao_pct": "7,25", "comissao_liberacao": "parcial", "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	carla := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(f.b, "Parafuso", map[string]any{"lojas": []map[string]any{{"loja_id": f.loja, "atual": "1000"}}}))
	expect(t, r, 201)
	paraf := r.M()["id"].(string)
	exec(`UPDATE itens SET comissao_pct=12.5 WHERE id=$1`, paraf)
	it := func(id, q string) map[string]any { return map[string]any{"item_id": id, "quantidade": q} }

	g1 := vendaDeComissao(t, c, f, f.ana, "2020-06-01", []map[string]any{it(paraf, "3"), it(f.servico, "1")},
		map[string]any{"desconto": "10", "desconto_tipo": "percentual", "frete": "12,37"})
	ex := parcelasBoleto(t, c, "2020-06-10", "100,00", "2020-06-12", "100,00", "2020-07-05", "164,19")
	ex["desconto"], ex["frete"] = "5,00", "9,99"
	g2 := vendaDeComissao(t, c, f, f.bruno, "2020-06-02", []map[string]any{it(paraf, "7"), it(f.servico, "1")}, ex)
	baixarEm(t, c, g2, 1, "2020-06-10", "100,00")
	baixarEm(t, c, g2, 2, "2020-06-12", "33,33")
	baixarEm(t, c, g2, 2, "2020-06-20", "33,33")
	baixarEm(t, c, g2, 3, "2020-07-05", "164,19")
	g3 := vendaDeComissao(t, c, f, carla, "2020-06-03", []map[string]any{it(paraf, "1"), it(paraf, "2"), it(f.servico, "1")},
		parcelasBoleto(t, c, "2020-06-08", "96,80", "2020-06-15", "200,00"))
	baixarEm(t, c, g3, 1, "2020-06-08", "96,80")
	exec(`UPDATE lancamento_baixas SET estornada_em = now() WHERE data = '2020-06-08'`)
	baixarEm(t, c, g3, 2, "2020-06-15", "111,11")
	g4 := vendaDeComissao(t, c, f, carla, "2020-05-28", []map[string]any{it(f.servico, "1")},
		parcelasBoleto(t, c, "2020-06-01", "125,00", "2020-06-30", "125,00"))
	baixarEm(t, c, g4, 1, "2020-06-01", "125,00")
	baixarEm(t, c, g4, 2, "2020-06-30", "125,00")

	devolverEm(t, h, c, g2, 2, "0,5", "2020-06-15")
	devolverEm(t, h, c, g1, 1, "1", "2020-06-18")
	devolverEm(t, h, c, g3, 1, "1", "2020-06-25")
	devolverEm(t, h, c, g2, 1, "2", "2020-07-01")
	devolverEm(t, h, c, g4, 1, "0,3", "2020-07-10")
	devolverEm(t, h, c, f.v5, 1, "0,5", "2020-03-20")

	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial comissão", "cnpj": "11222333000181"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	exec(`UPDATE pedidos SET loja_id=$1 WHERE id = ANY($2::uuid[])`, filial, []string{g3, f.v2})

	rotulos := map[string]string{f.ana: "ana", f.bruno: "bruno", carla: "carla", f.v1: "v1", f.v2: "v2", f.v5: "v5", g1: "g1", g2: "g2", g3: "g3", g4: "g4", paraf: "parafuso", f.loja: "loja", filial: "filial"}
	return f, rotulos
}

// relatorioAchatado lê os relatórios de comissão e devolve uma linha por vendedor, venda, devolução e linha de relatório.
func relatorioAchatado(t *testing.T, c *client, rotulos map[string]string) []string {
	t.Helper()
	out := []string{}
	add := func(prefixo string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, prefixo+" "+reUUID.ReplaceAllStringFunc(string(b), func(id string) string {
			if r, ok := rotulos[id]; ok {
				return r
			}
			return "id"
		}))
	}
	filial := ""
	for id, r := range rotulos {
		if r == "filial" {
			filial = id
		}
	}
	bruno := ""
	for id, r := range rotulos {
		if r == "bruno" {
			bruno = id
		}
	}
	for _, q := range []struct{ nome, query string }{
		{"mar-abr", "de=2020-03-01&ate=2020-04-30&loja_id=todas"},
		{"abr", "de=2020-04-01&ate=2020-04-30&loja_id=todas"},
		{"jun", "de=2020-06-01&ate=2020-06-30&loja_id=todas"},
		{"jul", "de=2020-07-01&ate=2020-07-31&loja_id=todas"},
		{"jun-jul", "de=2020-06-01&ate=2020-07-31&loja_id=todas"},
		{"dia15", "de=2020-06-15&ate=2020-06-15&loja_id=todas"},
		{"jun-loja-atual", "de=2020-06-01&ate=2020-06-30"},
		{"jun-filial", "de=2020-06-01&ate=2020-06-30&loja_id=" + filial},
		{"jun-bruno", "de=2020-06-01&ate=2020-06-30&loja_id=todas&vendedor_id=" + bruno},
	} {
		r := c.do("GET", "/v1/vendas/comissoes?"+q.query, nil)
		expect(t, r, 200)
		rel := r.M()
		for _, x := range rel["vendedores"].([]any) {
			v := x.(map[string]any)
			for _, s := range v["vendas"].([]any) {
				add(q.nome+" venda "+v["nome"].(string), s)
			}
			for _, d := range v["devolucoes"].([]any) {
				add(q.nome+" devolucao "+v["nome"].(string), d)
			}
			delete(v, "vendas")
			delete(v, "devolucoes")
			add(q.nome+" vendedor", v)
		}
		delete(rel, "vendedores")
		add(q.nome+" total", rel)
	}
	for _, q := range []struct{ nome, path string }{
		{"prod-jun", "comissoes-produtos?de=2020-06-01&ate=2020-06-30&comissao_percentual=sim&comissao_valor=sim"},
		{"prod-jun-frete", "comissoes-produtos?de=2020-06-01&ate=2020-06-30&considerar_frete=sim"},
		{"prod-jun-jul-frete", "comissoes-produtos?de=2020-06-01&ate=2020-07-31&considerar_frete=sim"},
		{"serv-jun-jul", "comissoes-servicos?de=2020-06-01&ate=2020-07-31&comissao_percentual=sim&comissao_valor=sim"},
		{"fin-mar", "comissao-financeira?de=2020-03-01&ate=2020-03-31&exibir_comissao_bruta=sim"},
		{"fin-jun", "comissao-financeira?de=2020-06-01&ate=2020-06-30&exibir_comissao_bruta=sim"},
		{"fin-jul", "comissao-financeira?de=2020-07-01&ate=2020-07-31&exibir_comissao_bruta=sim"},
		{"fin-jun-jul", "comissao-financeira?de=2020-06-01&ate=2020-07-31&exibir_comissao_bruta=sim"},
	} {
		rel := gerarRel(t, c, "/v1/relatorios/"+q.path+"&loja_id=todas&per_page=100")
		if rel.Total > 100 {
			t.Fatalf("%s não cabe em uma página: %d", q.nome, rel.Total)
		}
		add(q.nome+" cartoes", rel.Cartoes)
		for _, l := range rel.linhas() {
			add(q.nome+" linha", l)
		}
	}
	return out
}

// Equivalência: o resultado gravado em testdata saiu do caminho venda por venda. Vale também com as vendas em vários lotes.
func TestComissoesEquivalenciaGravada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Comissao Gravada")
	_, rotulos := montarGoldenComissoes(t, h, c)
	const arquivo = "testdata/comissoes_gravado.txt"
	quer, err := os.ReadFile(arquivo)
	if err != nil {
		t.Fatal(err)
	}
	padrao := vendas.LoteComissoes
	t.Cleanup(func() { vendas.LoteComissoes = padrao })
	for _, lote := range []int{padrao, 2, 1} {
		vendas.LoteComissoes = lote
		obtido := relatorioAchatado(t, c, rotulos)
		if strings.TrimRight(string(quer), "\n") != strings.Join(obtido, "\n") {
			for _, l := range obtido {
				t.Log("GRAVADO|" + l)
			}
			t.Fatalf("lote %d: o relatório difere de %s (linhas GRAVADO acima)", lote, arquivo)
		}
	}
}

// consultasDe conta as consultas ao banco de um GET (a segunda chamada, com os catálogos em cache já aquecidos).
func consultasDe(t *testing.T, c *client, cont *contadorConsultas, path string) int64 {
	t.Helper()
	expect(t, c.do("GET", path, nil), 200)
	antes := cont.n.Load()
	expect(t, c.do("GET", path, nil), 200)
	return cont.n.Load() - antes
}

// O relatório lê as vendas em lote: o número de consultas não cresce com o número de vendas do período.
func TestComissoesConsultas(t *testing.T) {
	cont := &contadorConsultas{}
	h := setupTracer(t, 0, cont, nil)
	c, _ := h.empresa("Comissao Consultas")
	f, _ := montarGoldenComissoes(t, h, c)
	paths := []string{
		"/v1/vendas/comissoes?de=2020-06-01&ate=2020-07-31&loja_id=todas",
		"/v1/relatorios/comissoes-servicos?de=2020-06-01&ate=2020-07-31&loja_id=todas",
	}
	var antes []int64
	for _, p := range paths {
		antes = append(antes, consultasDe(t, c, cont, p))
	}
	for range 10 {
		vendaDeComissao(t, c, f, f.ana, "2020-06-20", []map[string]any{{"item_id": f.servico, "quantidade": "1"}}, nil)
	}
	for i, p := range paths {
		depois := consultasDe(t, c, cont, p)
		t.Logf("CONSULTAS %s: %d e, com mais 10 vendas, %d", p, antes[i], depois)
		if depois != antes[i] {
			t.Errorf("%s: %d consultas viraram %d com mais 10 vendas (N+1?)", p, antes[i], depois)
		}
	}
}
