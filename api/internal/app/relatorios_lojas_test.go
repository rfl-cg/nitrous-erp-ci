package app_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

// LX-14g: relatório «Comparar lojas».

// colunasLojas pede todas as colunas, inclusive as da comparação, que não vêm marcadas por padrão.
const colunasLojas = "&colunas=loja,vendas,receita,var_receita,ticket,sobra,margem,var_sobra,estoque,inadimplencia,receita_ant,vendas_ant,ticket_ant,sobra_ant"

// linhasPorLoja lê o relatório (bloco principal) como mapas por nome de loja.
func linhasPorLoja(t *testing.T, c *client, path string) (map[string]map[string]string, relResp) {
	t.Helper()
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	var rel relResp
	r.JSON(&rel)
	if len(rel.Blocos) == 0 {
		t.Fatalf("sem bloco: %s", r.Body)
	}
	out := map[string]map[string]string{}
	for _, l := range rel.Blocos[0].Linhas {
		m := map[string]string{}
		for i, col := range rel.Blocos[0].Colunas {
			m[col.ID] = l[i]
		}
		out[m["loja"]] = m
	}
	return out, rel
}

// inserirVendaLojas grava uma venda concretizada de um item (custo gravado na linha), direto no banco.
func inserirVendaLojas(t *testing.T, h *harness, v cenarioVenda, loja string, num int, data, total, qtd, valor, custo string) {
	t.Helper()
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,data_venda,total,total_produtos,total_servicos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',$2,$3,$4,$5::date,$6::numeric,$6::numeric,0,0,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, num, v.sitVen["Concretizada"], v.cliente, data, total); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal,custo_unit)
 SELECT tenant_id,id,1,$3,'produto',$4::numeric,$5::numeric,$6::numeric,$7::numeric FROM pedidos WHERE loja_id=$1 AND numero_venda=$2`, loja, num, v.arroz, qtd, valor, total, custo); err != nil {
		t.Fatal(err)
	}
}

func TestRelatorioCompararLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "LX14G")
	v := montarVendas(t, x.admin)
	b := montarFin(t, x.admin)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	venda := func(loja string, num int, data, total, qtd, valor, custo string) {
		t.Helper()
		inserirVendaLojas(t, h, v, loja, num, data, total, qtd, valor, custo)
	}
	// Loja A em novembro: 30 (custo 12) e 20 (custo 8): receita 50, sobra 30. Em outubro (comparação): 25 (custo 10): sobra 15.
	venda(x.lojaA, 901, "2026-11-08", "30", "3", "10", "4")
	venda(x.lojaA, 902, "2026-11-09", "20", "2", "10", "4")
	venda(x.lojaA, 903, "2026-10-15", "25", "1", "25", "10")
	// Loja B em novembro: 100 (custo 40), sem vendas antes.
	venda(x.lojaB, 901, "2026-11-12", "100", "1", "100", "40")
	// Estoque a custo: 10 unidades a 3,00 na loja A e 4 a 5,00 na loja B (só o arroz tem saldo).
	exec(`UPDATE item_lojas SET atual=0`)
	// o saldo por loja nasce com o primeiro movimento da loja: a linha pode não existir ainda, então entra ou muda
	saldo := func(loja, atual, custo string) {
		t.Helper()
		exec(`INSERT INTO item_lojas(tenant_id,item_id,loja_id,atual,custo_medio) SELECT tenant_id,$1,id,$3::numeric,$4::numeric FROM lojas WHERE id=$2
 ON CONFLICT (item_id,loja_id) DO UPDATE SET atual=EXCLUDED.atual, custo_medio=EXCLUDED.custo_medio`, v.arroz, loja, atual, custo)
	}
	saldo(x.lojaA, "10", "3")
	saldo(x.lojaB, "4", "5")
	// Inadimplência: um título vencido em cada loja (a conta bancária vale nas duas lojas).
	exec(`INSERT INTO conta_bancaria_lojas(tenant_id,conta_id,loja_id) SELECT tenant_id,id,$2 FROM contas_bancarias WHERE id=$1 ON CONFLICT DO NOTHING`, b.conta, x.lojaB)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"descricao": "Vencida A", "vencimento": "2020-01-10", "valor": "100,00"})), 201)
	expect(t, x.adminB.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"descricao": "Vencida B", "vencimento": "2020-01-10", "valor": "40,00"})), 201)
	expect(t, x.admin.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"descricao": "Futura A", "vencimento": "2099-01-10", "valor": "500,00"})), 201)

	path := "/v1/relatorios/lojas?de=2026-11-01&ate=2026-11-30"
	m, rel := linhasPorLoja(t, x.admin, path+colunasLojas)
	if len(m) != 2 || rel.Total != 2 {
		t.Fatalf("lojas: %+v", m)
	}
	var a, bb map[string]string
	for nome, l := range m {
		if nome == "Filial B" {
			bb = l
		} else {
			a = l
		}
	}
	for campo, esperado := range map[string]string{"vendas": "2", "receita": "50.00", "ticket": "25.00", "sobra": "30.00", "margem": "60.00", "var_receita": "100.0", "var_sobra": "100.0",
		"estoque": "30.00", "inadimplencia": "100.00", "receita_ant": "25.00", "vendas_ant": "1"} {
		if a[campo] != esperado {
			t.Errorf("loja A %s = %q, esperava %q (%+v)", campo, a[campo], esperado, a)
		}
	}
	for campo, esperado := range map[string]string{"vendas": "1", "receita": "100.00", "ticket": "100.00", "sobra": "60.00", "margem": "60.00", "var_receita": "", "estoque": "20.00", "inadimplencia": "40.00"} {
		if bb[campo] != esperado {
			t.Errorf("loja B %s = %q, esperava %q (%+v)", campo, bb[campo], esperado, bb)
		}
	}
	if c := cartao(rel, "Receita"); c == nil || c["valor"] != "150.00" {
		t.Fatalf("cartão receita: %+v", rel.Cartoes)
	}
	// A receita da loja bate com o relatório de vendas que o usuário já conhece (a mesma venda concretizada, sem frete).
	if r := gerarRel(t, x.admin, "/v1/relatorios/sobra?loja_id="+x.lojaA+"&de=2026-11-01&ate=2026-11-30"); valorCartao(t, r, "Receita") != "50.00" || valorCartao(t, r, "Sobra") != "30.00" {
		t.Fatalf("sobra da loja A difere: %+v", r.Cartoes)
	}
	// Sem comparação: não há variação nem coluna de comparação preenchida.
	m, _ = linhasPorLoja(t, x.admin, path+"&comparar=nenhum"+colunasLojas)
	for _, l := range m {
		if l["var_receita"] != "" || l["receita_ant"] != "" {
			t.Fatalf("comparar=nenhum: %+v", l)
		}
	}
	// Ordenação: pela receita crescente a loja A vem primeiro.
	r := x.admin.do("GET", path+"&sort=receita&order=asc", nil)
	expect(t, r, 200)
	var ord relResp
	r.JSON(&ord)
	if ord.linhas()[0][0] == "Filial B" {
		t.Fatalf("ordem: %+v", ord.linhas())
	}

	// Usuário só da loja A vê só a loja A; pedir a B é 403.
	u := usuarioComLojas(t, h, x.admin, "LX14G Loja A", []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, []string{x.lojaA})
	m, _ = linhasPorLoja(t, u, path)
	if len(m) != 1 || m["Filial B"] != nil {
		t.Fatalf("só A: %+v", m)
	}
	for _, l := range m {
		if l["receita"] != "50.00" || l["estoque"] != "" || l["inadimplencia"] != "" || l["sobra"] != "" {
			t.Fatalf("sem custos, estoque nem financeiro: %+v", l)
		}
	}
	ehProblema403(t, u.do("GET", path+"&loja_id="+x.lojaB, nil), "comparar na loja B")

	// Outra empresa não enxerga nada desta.
	outra, _ := h.empresa("LX14G Outra")
	m, _ = linhasPorLoja(t, outra, path)
	for nome, l := range m {
		if l["receita"] != "0.00" || strings.Contains(nome, "Filial B") {
			t.Fatalf("outra empresa: %+v", m)
		}
	}
}

// Bordas: ano passado, período sem vendas, datas parciais, período padrão, sobra negativa e quem não vê custos.
func TestRelatorioCompararLojasBordas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "LX14GB")
	v := montarVendas(t, x.admin)
	hoje := time.Now().UTC().Add(-3 * time.Hour)
	mesAtual := hoje.Format("2006-01") + "-15"
	// Loja A: venda deste mês com prejuízo (receita 10, custo 30 = sobra -20) e uma de um ano antes com lucro (receita 40, custo 10 = sobra 30).
	inserirVendaLojas(t, h, v, x.lojaA, 801, "2026-11-10", "10", "1", "10", "30")
	inserirVendaLojas(t, h, v, x.lojaA, 802, "2025-11-10", "40", "1", "40", "10")
	// Loja B: nada em novembro de 2026.
	base := "/v1/relatorios/lojas?de=2026-11-01&ate=2026-11-30"

	// Ano passado: receita 10 sobre 40 = -75,0%; sobra -20 sobre 30 = -166,7%.
	m, _ := linhasPorLoja(t, x.admin, base+"&comparar=ano_passado"+colunasLojas)
	var a, b map[string]string
	for nome, l := range m {
		if nome == "Filial B" {
			b = l
		} else {
			a = l
		}
	}
	for campo, esperado := range map[string]string{"receita": "10.00", "sobra": "-20.00", "margem": "-200.00", "receita_ant": "40.00", "sobra_ant": "30.00", "var_receita": "-75.0", "var_sobra": "-166.7"} {
		if a[campo] != esperado {
			t.Errorf("loja A %s = %q, esperava %q (%+v)", campo, a[campo], esperado, a)
		}
	}
	// Loja sem vendas aparece com zeros, sem margem nem variação.
	for campo, esperado := range map[string]string{"vendas": "0", "receita": "0.00", "ticket": "0.00", "margem": "", "var_receita": "", "var_sobra": ""} {
		if b[campo] != esperado {
			t.Errorf("loja B %s = %q, esperava %q (%+v)", campo, b[campo], esperado, b)
		}
	}
	// Período anterior sem nada (outubro): a variação fica vazia, não infinita.
	m, _ = linhasPorLoja(t, x.admin, base+colunasLojas)
	for nome, l := range m {
		if nome != "Filial B" && (l["receita_ant"] != "0.00" || l["var_receita"] != "" || l["var_sobra"] != "") {
			t.Errorf("sem período anterior: %+v", l)
		}
	}
	// Datas parciais ou invertidas: o relatório abre, sem comparação.
	for _, q := range []string{"?de=2026-11-01", "?ate=2026-11-30", "?de=2026-11-30&ate=2026-11-01"} {
		r := x.admin.do("GET", "/v1/relatorios/lojas"+q, nil)
		if q == "?de=2026-11-30&ate=2026-11-01" {
			expect(t, r, 422) // a validação dos filtros recusa o período invertido
			continue
		}
		expect(t, r, 200)
		var rel relResp
		r.JSON(&rel)
		if rel.Total != 2 {
			t.Fatalf("%s: %s", q, r.Body)
		}
		for _, l := range rel.Blocos[0].Linhas {
			for i, col := range rel.Blocos[0].Colunas {
				if col.ID == "var_receita" && l[i] != "" {
					t.Errorf("%s: variação sem período completo: %v", q, l)
				}
			}
		}
	}
	// Sem datas: o mês atual (venda de 2026-11 só entra se o mês for esse; aqui basta abrir com as duas lojas).
	inserirVendaLojas(t, h, v, x.lojaB, 803, mesAtual, "70", "1", "70", "20")
	m, _ = linhasPorLoja(t, x.admin, "/v1/relatorios/lojas")
	if len(m) != 2 || m["Filial B"]["receita"] != "70.00" || m["Filial B"]["sobra"] != "50.00" {
		t.Fatalf("mês atual: %+v", m)
	}

	// Quem não vê custos: sem sobra, margem, estoque nem as colunas de comparação de custo.
	u := usuarioComLojas(t, h, x.admin, "LX14GB sem custo", []string{"relatorios.vendas.ver", "vendas.vendas.ver", "relatorios.estoque.ver", "itens.produtos.ver"}, []string{x.lojaA, x.lojaB})
	r := u.do("GET", base, nil)
	expect(t, r, 200)
	var rel relResp
	r.JSON(&rel)
	for _, col := range rel.Blocos[0].Colunas {
		switch col.ID {
		case "sobra", "margem", "var_sobra", "estoque", "sobra_ant":
			t.Errorf("coluna de custo %s apareceu sem relatorios.custos.ver", col.ID)
		}
	}
	if cartao(rel, "Sobra") != nil {
		t.Errorf("cartão de sobra sem custos: %+v", rel.Cartoes)
	}
}
