package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// R-06: Clientes que mais compram e Curva ABC de produtos e de clientes.

type graficoRel struct {
	Grafico *struct {
		Titulo    string `json:"titulo"`
		Subtitulo string `json:"subtitulo"`
		Pontos    []struct {
			Rotulo    string `json:"rotulo"`
			Valor     string `json:"valor"`
			Acumulado string `json:"acumulado"`
			Classe    string `json:"classe"`
		} `json:"pontos"`
	} `json:"grafico"`
}

// cenarioABC monta as vendas à mão (loja A e loja B, novembro de 2026). Todas concretizadas.
//
// Loja A:
//
//	1001 Serra   arroz 50×10=500, sabonete coco 10×30=300                      total 800
//	1002 Beta    limão 5×20=100, copo 5×10=50, kit 5×10=50, frete 20           total 220
//	1003 Gama    instalação 2×100=200, frete 20                                total 220
//	1004 (sem cliente) instalação 1×100                                        total 100
//	1005 Serra   instalação 1×100                                              total 100
//
// Loja B: 2001, 2002 e 2003 de Serra: arroz 80, coco 15 e copo 5 (80%, 95% e 100% do total).
type cenarioABCDados struct {
	x          cenarioLojas
	v          cenarioVenda
	beta, gama string
}

func montarABC(t *testing.T, h *harness, nome string) cenarioABCDados {
	t.Helper()
	var d cenarioABCDados
	d.x = novoCenarioLojas(t, h, nome)
	d.v = montarVendas(t, d.x.admin)
	r := d.x.admin.do("POST", "/v1/clientes", clientePF("52998224725", "Beta Silva", "Salvador"))
	expect(t, r, 201)
	d.beta = r.M()["id"].(string)
	r = d.x.admin.do("POST", "/v1/clientes", clientePF("11144477735", "Gama Souza", "Salvador"))
	expect(t, r, 201)
	d.gama = r.M()["id"].(string)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	venda := func(loja string, num int, cliente string, data string, total, produtos, servicos, frete string) {
		var c any
		if cliente != "" {
			c = cliente
		}
		exec(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,data_venda,total,total_produtos,total_servicos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',$2,$3,$4,$5,$6,$7,$8,$9,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, num, d.v.sitVen["Concretizada"], c, data, total, produtos, servicos, frete)
	}
	linha := func(loja string, num, ordem int, item, tipo, qtd, valor, sub string) {
		exec(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal,custo_unit)
 SELECT tenant_id,id,$3,$4,$5,$6,$7,$8,0 FROM pedidos WHERE loja_id=$1 AND numero_venda=$2`, loja, num, ordem, item, tipo, qtd, valor, sub)
	}
	a, b := d.x.lojaA, d.x.lojaB
	venda(a, 1001, d.v.cliente, "2026-11-03", "800", "800", "0", "0")
	linha(a, 1001, 1, d.v.arroz, "produto", "50", "10", "500")
	linha(a, 1001, 2, d.v.coco, "produto", "10", "30", "300")
	venda(a, 1002, d.beta, "2026-11-04", "220", "200", "0", "20")
	linha(a, 1002, 1, d.v.limao, "produto", "5", "20", "100")
	linha(a, 1002, 2, d.v.copo, "produto", "5", "10", "50")
	linha(a, 1002, 3, d.v.kit, "produto", "5", "10", "50")
	venda(a, 1003, d.gama, "2026-11-05", "220", "0", "200", "20")
	linha(a, 1003, 1, d.v.servico, "servico", "2", "100", "200")
	venda(a, 1004, "", "2026-11-06", "100", "0", "100", "0")
	linha(a, 1004, 1, d.v.servico, "servico", "1", "100", "100")
	venda(a, 1005, d.v.cliente, "2026-11-07", "100", "0", "100", "0")
	linha(a, 1005, 1, d.v.servico, "servico", "1", "100", "100")
	venda(b, 2001, d.v.cliente, "2026-11-03", "80", "80", "0", "0")
	linha(b, 2001, 1, d.v.arroz, "produto", "8", "10", "80")
	venda(b, 2002, d.v.cliente, "2026-11-04", "15", "15", "0", "0")
	linha(b, 2002, 1, d.v.coco, "produto", "1", "15", "15")
	venda(b, 2003, d.v.cliente, "2026-11-05", "5", "5", "0", "0")
	linha(b, 2003, 1, d.v.copo, "produto", "1", "5", "5")
	return d
}

// cartoesABC devolve valor, detalhe e percentual de cada cartão, por rótulo.
func cartoesABC(t *testing.T, r relResp) map[string][3]string {
	t.Helper()
	out := map[string][3]string{}
	for _, c := range r.Cartoes {
		p, _ := c["percentual"].(string)
		d, _ := c["detalhe"].(string)
		out[c["rotulo"].(string)] = [3]string{c["valor"].(string), d, p}
	}
	return out
}

func TestRelatoriosCurvaABCProdutos(t *testing.T) {
	h := setup(t)
	d := montarABC(t, h, "R06 ABC produtos")
	x, v := d.x, d.v
	base := "?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	u := usuarioComLojas(t, h, x.admin, "R06 Loja A", []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, []string{x.lojaA})

	// Produtos e serviços (padrão, sem frete): arroz 500, instalação 400 (200+100+100), sabonete coco 300, limão 100,
	// copo 50 e kit 50 (empate: copo vem antes, pelo nome). Total 1.400; acumulado 500, 900, 1.200, 1.300, 1.350, 1.400.
	r := gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base)
	m := r.mapas()
	if r.Total != 6 || len(m) != 6 {
		t.Fatalf("linhas: %+v", r)
	}
	esperado := []struct{ nome, qtd, unit, valor, acum, pct, pctAc, classe string }{
		{"Arroz 5 kg", "50", "10.00", "500.00", "500.00", "35.71", "35.71", "A"},
		{"Instalação", "4", "100.00", "400.00", "900.00", "28.57", "64.29", "A"},
		{"Sabonete - Coco", "10", "30.00", "300.00", "1200.00", "21.43", "85.71", "B"},
		{"Sabonete - Limão", "5", "20.00", "100.00", "1300.00", "7.14", "92.86", "B"},
		{"Copo", "5", "10.00", "50.00", "1350.00", "3.57", "96.43", "C"},
		{"Kit festa", "5", "10.00", "50.00", "1400.00", "3.57", "100.00", "C"},
	}
	for i, e := range esperado {
		l := m[i]
		if l["nome"] != e.nome || l["quantidade"] != e.qtd || l["valor_unit"] != e.unit || l["valor_total"] != e.valor || l["acumulado"] != e.acum || l["porcentagem"] != e.pct || l["pct_acumulada"] != e.pctAc || l["classe"] != e.classe {
			t.Fatalf("linha %d: %+v, esperava %+v", i, l, e)
		}
	}
	cs := cartoesABC(t, r)
	if cs["Curva A"] != [3]string{"900.00", "qtd. 2 · 64,29% do valor", "64.29"} || cs["Curva B"] != [3]string{"400.00", "qtd. 2 · 28,57% do valor", "28.57"} ||
		cs["Curva C"] != [3]string{"100.00", "qtd. 2 · 7,14% do valor", "7.14"} || cs["Total"][0] != "1400.00" || cs["Total"][1] != "6 produtos · quantidade total 79" || len(r.Cartoes) != 6 {
		t.Fatalf("cartões: %+v", cs)
	}
	// Gráfico: as seis barras, com o acumulado.
	var g graficoRel
	x.admin.do("GET", "/v1/relatorios/curva-abc-produtos"+base, nil).JSON(&g)
	if g.Grafico == nil || len(g.Grafico.Pontos) != 6 || g.Grafico.Titulo != "Os 6 produtos que mais venderam" || g.Grafico.Pontos[0].Rotulo != "Arroz 5 kg" || g.Grafico.Pontos[0].Valor != "500.00" ||
		g.Grafico.Pontos[2].Acumulado != "85.71" || g.Grafico.Pontos[2].Classe != "B" || !strings.Contains(g.Grafico.Subtitulo, "percentual acumulado") {
		t.Fatalf("gráfico: %+v", g.Grafico)
	}

	// Só produtos (com frete rateado, como Produtos vendidos): arroz 500, coco 300, limão 110, copo 55 e kit 55 = 1.020;
	// acumulados 500, 800, 910, 965 e 1.020. O total fecha com o cartão de Produtos vendidos.
	r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base+"&tipo=produto")
	m = r.mapas()
	if classes := strings.Join([]string{m[0]["classe"], m[1]["classe"], m[2]["classe"], m[3]["classe"], m[4]["classe"]}, ""); r.Total != 5 || classes != "AABBC" || m[2]["valor_total"] != "110.00" || m[3]["nome"] != "Copo" || m[4]["nome"] != "Kit festa" || m[4]["pct_acumulada"] != "100.00" {
		t.Fatalf("só produtos: %+v", m)
	}
	pv := gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base)
	if cartoesABC(t, r)["Total"][0] != "1020.00" || cartao(pv, "Valor total")["valor"] != "1020.00" {
		t.Fatalf("total × Produtos vendidos: %+v %+v", r.Cartoes, pv.Cartoes)
	}
	// Só serviços: 400 de instalação, sem frete, como Serviços prestados.
	r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base+"&tipo=servico")
	sp := gerarRel(t, x.admin, "/v1/relatorios/servicos-prestados"+base)
	if r.Total != 1 || r.mapas()[0]["classe"] != "A" || cartoesABC(t, r)["Total"][0] != "400.00" || cartao(sp, "Valor total")["valor"] != "400.00" {
		t.Fatalf("serviços: %+v", r)
	}

	// Filtro de classe: só esconde linhas; os cartões continuam os do conjunto todo.
	r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base+"&classe=B")
	if m = r.mapas(); r.Total != 2 || len(m) != 2 || m[0]["nome"] != "Sabonete - Coco" || m[1]["nome"] != "Sabonete - Limão" || m[1]["pct_acumulada"] != "92.86" || cartoesABC(t, r)["Total"][0] != "1400.00" {
		t.Fatalf("classe B: %+v", r)
	}
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base+"&classe=C"); r.Total != 2 {
		t.Fatalf("classe C: %+v", r)
	}
	x.admin.do("GET", "/v1/relatorios/curva-abc-produtos"+base+"&classe=B", nil).JSON(&g)
	if len(g.Grafico.Pontos) != 2 || g.Grafico.Pontos[0].Rotulo != "Sabonete - Coco" {
		t.Fatalf("gráfico da classe B: %+v", g.Grafico)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-produtos"+base+"&classe=D", nil), 422)

	// Ordem crescente inverte a lista, sem mudar as classes; paginação.
	r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base+"&order=asc")
	if m = r.mapas(); m[0]["nome"] != "Kit festa" || m[0]["classe"] != "C" || m[5]["nome"] != "Arroz 5 kg" {
		t.Fatalf("ordem crescente: %+v", m)
	}
	r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base+"&per_page=2&page=2")
	if m = r.mapas(); r.Total != 6 || len(m) != 2 || m[0]["nome"] != "Sabonete - Coco" || m[0]["acumulado"] != "1200.00" {
		t.Fatalf("página 2: %+v", r)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-produtos"+base+"&sort=nome", nil), 422) // só o valor ordena

	// Devolução de 10 arroz (100) da venda 1001: só vale com «Considerar devoluções». Arroz empata com a instalação em 400.
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',100 FROM pedidos WHERE loja_id=$1 AND numero_venda=1001 RETURNING *)
 INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,10,100 FROM d`, x.lojaA, v.arroz)
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base); cartoesABC(t, r)["Total"][0] != "1400.00" {
		t.Fatalf("sem considerar devoluções: %+v", r.Cartoes)
	}
	r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base+"&considerar_devolucoes=sim")
	if m = r.mapas(); m[0]["nome"] != "Arroz 5 kg" || m[1]["nome"] != "Instalação" || m[0]["quantidade"] != "40" || m[0]["valor_total"] != "400.00" || cartoesABC(t, r)["Total"][0] != "1300.00" {
		t.Fatalf("com devoluções: %+v", m)
	}

	// Filtros: canal e situação inexistentes (422), cliente de outra empresa (422), filtros de outro relatório (422).
	zero := "00000000-0000-0000-0000-000000000001"
	for _, f := range []string{"canal_id", "situacao_id"} {
		expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-produtos"+base+"&"+f+"="+zero, nil), 422)
	}
	for _, f := range []string{"cliente_id", "vendedor_id", "grupo_id", "considerar_frete", "ordenar_por"} {
		expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-produtos"+base+"&"+f+"="+zero, nil), 422)
	}

	// Período: de mês a mês, no máximo 12 meses.
	expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-produtos?loja_id="+x.lojaA+"&de=2025-11-01&ate=2026-11-30", nil), 422)      // 13 meses
	expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-produtos?loja_id="+x.lojaA+"&de=2026-01-01&ate=2027-01-01", nil), 422)      // 13 meses
	expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-produtos?loja_id="+x.lojaA+"&de=2026-11-01", nil), 422)                     // falta o fim
	gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos?loja_id="+x.lojaA+"&de=2025-12-01&ate=2026-11-30")                        // 12 meses
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos?loja_id="+x.lojaA+"&de=2026-01-31&ate=2026-12-01"); r.Total != 6 { // 12 meses, de mês a mês
		t.Fatalf("12 meses: %+v", r)
	}
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos?loja_id="+x.lojaA+"&de=2026-12-01&ate=2026-12-31"); r.Total != 0 || len(r.Cartoes) != 6 {
		t.Fatalf("período sem vendas: %+v", r)
	}

	// Lojas: a loja B tem 80/15/5 (os cortes exatos de 80% e 95%); quem só tem a loja A não vê a B.
	r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos?loja_id="+x.lojaB+"&de=2026-11-01&ate=2026-11-30")
	if m = r.mapas(); r.Total != 3 || m[0]["classe"] != "A" || m[0]["pct_acumulada"] != "80.00" || m[1]["classe"] != "B" || m[1]["pct_acumulada"] != "95.00" || m[2]["classe"] != "C" {
		t.Fatalf("loja B: %+v", m)
	}
	expect(t, u.do("GET", "/v1/relatorios/curva-abc-produtos?loja_id="+x.lojaB, nil), 403)
	if r = gerarRel(t, u, "/v1/relatorios/curva-abc-produtos?loja_id=todas&de=2026-11-01&ate=2026-11-30"); r.Total != 6 || cartoesABC(t, r)["Total"][0] != "1400.00" {
		t.Fatalf("lojas do usuário: %+v", r.Cartoes)
	}
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos?loja_id=todas&de=2026-11-01&ate=2026-11-30"); cartoesABC(t, r)["Total"][0] != "1500.00" {
		t.Fatalf("todas as lojas: %+v", r.Cartoes)
	}

	// Custo, lucro e margem só com relatorios.custos.ver (decisão de 16/11/2026; o teste completo está em
	// TestRelatoriosABCCustoLucroMargem): u não os recebe e o administrador sim.
	if b := strings.ToLower(string(u.do("GET", "/v1/relatorios/curva-abc-produtos"+base, nil).Body)); strings.Contains(b, "custo") || strings.Contains(b, "lucro") || strings.Contains(b, "margem") {
		t.Fatalf("custo vazou: %s", b)
	}
	if l := gerarRel(t, x.admin, "/v1/relatorios/curva-abc-produtos"+base).mapas()[0]; l["custo"] != "0.00" || l["lucro"] != "500.00" {
		t.Fatalf("administrador vê custo e lucro: %+v", l)
	}

	// Exportação (CSV): cabeçalho e uma linha por produto.
	csv := x.admin.do("GET", "/v1/relatorios/curva-abc-produtos/exportar?formato=csv&loja_id="+x.lojaA+"&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, csv, 200)
	if linhas := strings.Split(strings.TrimSpace(string(csv.Body)), "\n"); len(linhas) != 7 || !strings.Contains(linhas[0], "Porcentagem acumulada") || !strings.Contains(linhas[1], "Arroz 5 kg") {
		t.Fatalf("csv: %q", csv.Body)
	}

	// Catálogo, permissão e outra empresa.
	sem := usuarioComLojas(t, h, x.admin, "R06 Sem Perm", []string{"cadastros.clientes.ver"}, []string{x.lojaA})
	outro, _ := h.empresa("R06 outra empresa")
	for _, id := range []string{"curva-abc-produtos", "curva-abc-clientes", "clientes-que-mais-compram"} {
		expect(t, sem.do("GET", "/v1/relatorios/"+id, nil), 403)
		if ids := strings.Join(idsCatalogo(t, sem), ","); strings.Contains(ids, id) {
			t.Fatalf("catálogo mostrou %s", id)
		}
		if ids := strings.Join(idsCatalogo(t, x.admin), ","); !strings.Contains(ids, id) {
			t.Fatalf("catálogo do administrador sem %s", id)
		}
		if o := gerarRel(t, outro, "/v1/relatorios/"+id+"?loja_id=todas&de=2026-11-01&ate=2026-11-30"); o.Total != 0 {
			t.Fatalf("%s vazou entre empresas: %+v", id, o)
		}
	}
	expect(t, outro.do("GET", "/v1/relatorios/curva-abc-produtos?canal_id="+zero, nil), 422)
	expect(t, outro.do("GET", "/v1/relatorios/curva-abc-clientes?cliente_id="+v.cliente, nil), 422) // cliente de outra empresa
}

func TestRelatoriosCurvaABCClientesEClientesQueMaisCompram(t *testing.T) {
	h := setup(t)
	d := montarABC(t, h, "R06 ABC clientes")
	x, v := d.x, d.v
	base := "?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	u := usuarioComLojas(t, h, x.admin, "R06 Loja A cli", []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, []string{x.lojaA})

	// Curva de clientes: Serra 900 (1001 e 1005), Beta 220 e Gama 220 (empate: Beta vem antes pelo nome). A venda sem
	// cliente (100) fica fora. Total 1.340; acumulado 900, 1.120 e 1.340.
	r := gerarRel(t, x.admin, "/v1/relatorios/curva-abc-clientes"+base)
	m := r.mapas()
	if r.Total != 3 || m[0]["nome"] != "Comercial Serra Ltda" || m[0]["quantidade"] != "2" || m[0]["valor_unit"] != "450.00" || m[0]["valor_total"] != "900.00" || m[0]["porcentagem"] != "67.16" || m[0]["pct_acumulada"] != "67.16" || m[0]["classe"] != "A" ||
		m[1]["nome"] != "Beta Silva" || m[1]["acumulado"] != "1120.00" || m[1]["pct_acumulada"] != "83.58" || m[1]["classe"] != "B" || m[2]["nome"] != "Gama Souza" || m[2]["acumulado"] != "1340.00" || m[2]["classe"] != "C" {
		t.Fatalf("clientes: %+v", m)
	}
	cs := cartoesABC(t, r)
	if cs["Curva A"] != [3]string{"900.00", "qtd. 1 · 67,16% do valor", "67.16"} || cs["Curva B"] != [3]string{"220.00", "qtd. 1 · 16,42% do valor", "16.42"} || cs["Curva C"][0] != "220.00" || cs["Total"][0] != "1340.00" || cs["Total"][1] != "3 clientes · quantidade total 4" {
		t.Fatalf("cartões: %+v", cs)
	}
	// O total fecha com o Relatório de vendas: 1.440 menos a venda do consumidor (100).
	vendas := gerarRel(t, x.admin, "/v1/relatorios/vendas"+base)
	if cartao(vendas, "Valor total")["valor"] != "1440.00" {
		t.Fatalf("vendas: %+v", vendas.Cartoes)
	}
	var g graficoRel
	x.admin.do("GET", "/v1/relatorios/curva-abc-clientes"+base, nil).JSON(&g)
	if g.Grafico == nil || len(g.Grafico.Pontos) != 3 || g.Grafico.Titulo != "Os 3 clientes que mais compraram" || g.Grafico.Pontos[1].Acumulado != "83.58" {
		t.Fatalf("gráfico: %+v", g.Grafico)
	}
	// Classe, cliente e vendedor.
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-clientes"+base+"&classe=A"); r.Total != 1 || r.mapas()[0]["nome"] != "Comercial Serra Ltda" || cartoesABC(t, r)["Total"][0] != "1340.00" {
		t.Fatalf("classe A: %+v", r)
	}
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-clientes"+base+"&cliente_id="+d.beta); r.Total != 1 || r.mapas()[0]["classe"] != "A" || r.mapas()[0]["pct_acumulada"] != "100.00" { // sozinho, o primeiro é A
		t.Fatalf("filtro de cliente: %+v", r)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-clientes"+base+"&vendedor_id=00000000-0000-0000-0000-000000000001", nil), 422)
	expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-clientes"+base+"&tipo=produto", nil), 422)
	expect(t, x.admin.do("GET", "/v1/relatorios/curva-abc-clientes?loja_id="+x.lojaA+"&de=2025-11-01&ate=2026-11-30", nil), 422)

	// Devolução de 100 na venda do Serra, só com «Considerar devoluções»: Serra cai para 800.
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',100 FROM pedidos WHERE loja_id=$1 AND numero_venda=1001`, x.lojaA); err != nil {
		t.Fatal(err)
	}
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-clientes"+base); cartoesABC(t, r)["Total"][0] != "1340.00" {
		t.Fatalf("sem devoluções: %+v", r.Cartoes)
	}
	if r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-clientes"+base+"&considerar_devolucoes=sim"); r.mapas()[0]["valor_total"] != "800.00" || cartoesABC(t, r)["Total"][0] != "1240.00" {
		t.Fatalf("com devoluções: %+v", r.mapas())
	}

	// Loja B: um cliente só (Serra, 100): é A com 100%.
	r = gerarRel(t, x.admin, "/v1/relatorios/curva-abc-clientes?loja_id="+x.lojaB+"&de=2026-11-01&ate=2026-11-30")
	if m = r.mapas(); r.Total != 1 || m[0]["classe"] != "A" || m[0]["quantidade"] != "3" || m[0]["valor_total"] != "100.00" {
		t.Fatalf("loja B: %+v", m)
	}
	expect(t, u.do("GET", "/v1/relatorios/curva-abc-clientes?loja_id="+x.lojaB, nil), 403)
	if r = gerarRel(t, u, "/v1/relatorios/curva-abc-clientes?loja_id=todas&de=2026-11-01&ate=2026-11-30"); cartoesABC(t, r)["Total"][0] != "1340.00" {
		t.Fatalf("lojas do usuário: %+v", r.Cartoes)
	}

	// Clientes que mais compram (a devolução continua lançada, mas desmarcada): sem cartões, uma linha por cliente.
	// Ordem padrão = Quantidade (Serra 2 vendas; Beta e Gama 1 cada, empatados em 220, pelo nome). CPF/CNPJ formatado.
	r = gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base)
	m = r.mapas()
	if r.Total != 3 || len(r.Cartoes) != 0 || m[0]["cliente"] != "Comercial Serra Ltda" || m[0]["documento"] != "11.222.333/0001-81" || m[0]["quantidade"] != "2" || m[0]["valor_total"] != "900.00" ||
		m[1]["cliente"] != "Beta Silva" || m[1]["documento"] != "529.982.247-25" || m[2]["cliente"] != "Gama Souza" {
		t.Fatalf("mais compram: %+v", r)
	}
	// Ordenar por quantidade (do filtro): Serra tem 2 vendas; o empate segue pelo valor e pelo nome.
	if m = gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base+"&ordenar_por=quantidade").mapas(); m[0]["cliente"] != "Comercial Serra Ltda" || m[1]["cliente"] != "Beta Silva" {
		t.Fatalf("por quantidade: %+v", m)
	}
	// Uma coluna pedida em sort vence o filtro; ordem crescente por nome.
	if m = gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base+"&ordenar_por=quantidade&sort=cliente&order=asc").mapas(); m[0]["cliente"] != "Beta Silva" || m[2]["cliente"] != "Gama Souza" {
		t.Fatalf("sort vence ordenar_por: %+v", m)
	}
	// Considerar trocas/devoluções: Serra 800.
	if m = gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base+"&considerar_devolucoes=sim").mapas(); m[0]["valor_total"] != "800.00" || m[0]["quantidade"] != "2" {
		t.Fatalf("devoluções: %+v", m)
	}
	// Total fecha com o Relatório de vendas e com a curva (sem a venda do consumidor).
	soma := 0
	for _, l := range gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base).mapas() {
		switch l["valor_total"] {
		case "900.00":
			soma += 900
		case "220.00":
			soma += 220
		}
	}
	if soma != 1340 {
		t.Fatalf("soma %d", soma)
	}
	// Filtros: cliente, vendedor/centro/situação inexistentes (422).
	if r = gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base+"&cliente_id="+d.gama); r.Total != 1 {
		t.Fatalf("cliente: %+v", r)
	}
	zero := "00000000-0000-0000-0000-000000000001"
	for _, f := range []string{"cliente_id", "vendedor_id", "centro_custo_id", "situacao_id"} {
		expect(t, x.admin.do("GET", "/v1/relatorios/clientes-que-mais-compram"+base+"&"+f+"="+zero, nil), 422)
	}
	for _, q := range []string{"&classe=A", "&canal_id=" + zero, "&ordenar_por=nome", "&considerar_frete=sim"} {
		expect(t, x.admin.do("GET", "/v1/relatorios/clientes-que-mais-compram"+base+q, nil), 422)
	}
	// Lojas e exportação.
	expect(t, u.do("GET", "/v1/relatorios/clientes-que-mais-compram?loja_id="+x.lojaB, nil), 403)
	if r = gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram?loja_id="+x.lojaB+"&de=2026-11-01&ate=2026-11-30"); r.Total != 1 || r.mapas()[0]["quantidade"] != "3" {
		t.Fatalf("loja B: %+v", r)
	}
	csv := x.admin.do("GET", "/v1/relatorios/clientes-que-mais-compram/exportar?formato=csv&loja_id="+x.lojaA+"&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, csv, 200)
	if linhas := strings.Split(strings.TrimSpace(string(csv.Body)), "\n"); len(linhas) != 4 || !strings.Contains(linhas[1], "Comercial Serra") {
		t.Fatalf("csv: %q", csv.Body)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/clientes-que-mais-compram/exportar?formato=xlsx&loja_id="+x.lojaA, nil), 200)
	_ = v
}

func TestRelatoriosABCMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("R06 MCP")
	s := h.sessaoMCP(t, c)
	for _, id := range []string{"curva-abc-produtos", "curva-abc-clientes"} {
		res, err := s.CallTool(context.Background(), mcpGerar(id, map[string]string{"de": "2026-11-01", "ate": "2026-11-30", "classe": "A"}))
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %v", id, err, textoMCP(res))
		}
		var out relResp
		if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil || out.Total != 0 || len(out.Cartoes) != 4 || !strings.Contains(textoMCP(res), `"pontos":[]`) {
			t.Fatalf("%s saída: %v %s", id, err, textoMCP(res))
		}
		if res, _ = s.CallTool(context.Background(), mcpGerar(id, map[string]string{"de": "2025-01-01", "ate": "2026-11-30"})); !res.IsError {
			t.Fatalf("%s: período de mais de 12 meses devia falhar", id)
		}
	}
	res, err := s.CallTool(context.Background(), mcpGerar("clientes-que-mais-compram", map[string]string{"ordenar_por": "quantidade"}))
	if err != nil || res.IsError {
		t.Fatalf("clientes-que-mais-compram: %v %v", err, textoMCP(res))
	}
	if res, _ = s.CallTool(context.Background(), mcpGerar("clientes-que-mais-compram", map[string]string{"classe": "A"})); !res.IsError {
		t.Fatalf("filtro não aceito devia falhar: %v", textoMCP(res))
	}
	if res, _ = s.CallTool(context.Background(), mcpGerar("curva-abc-clientes", map[string]string{"tipo": "produto"})); !res.IsError {
		t.Fatalf("filtro não aceito devia falhar: %v", textoMCP(res))
	}
}

// custosABC lança o custo histórico (custo_unit) nas linhas do cenário da loja A:
// arroz 6, sabonete coco 20 e copo 4; instalação 30 nas vendas 1003 e 1004 (a 1005 fica sem custo, que em serviço não
// gera aviso); limão e kit ficam sem custo.
func custosABC(t *testing.T, h *harness, d cenarioABCDados) {
	t.Helper()
	set := func(num int, item, custo string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedido_itens x SET custo_unit=$4 FROM pedidos p
 WHERE x.pedido_id=p.id AND p.loja_id=$1 AND p.numero_venda=$2 AND x.item_id=$3`, d.x.lojaA, num, item, custo); err != nil {
			t.Fatal(err)
		}
	}
	set(1001, d.v.arroz, "6")
	set(1001, d.v.coco, "20")
	set(1002, d.v.copo, "4")
	set(1003, d.v.servico, "30")
	set(1004, d.v.servico, "30")
}

// ordemMapas devolve o campo de cada linha, na ordem da resposta.
func ordemMapas(r relResp, campo string) []string {
	var out []string
	for _, m := range r.mapas() {
		out = append(out, m[campo])
	}
	return out
}

func mesmaLista(a, b []string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

func TestRelatoriosABCCustoLucroMargem(t *testing.T) {
	h := setup(t)
	d := montarABC(t, h, "R06 ABC custos")
	custosABC(t, h, d)
	x, v := d.x, d.v
	base := "?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	perm := []string{"relatorios.vendas.ver", "vendas.vendas.ver"}
	com := usuarioComLojas(t, h, x.admin, "R06 Com Custo", append([]string{"relatorios.custos.ver"}, perm...), []string{x.lojaA})
	sem := usuarioComLojas(t, h, x.admin, "R06 Sem Custo", perm, []string{x.lojaA})

	// Curva de produtos (valor, custo, lucro, margem = lucro ÷ custo, aviso):
	// arroz 500, 50×6=300, 200, 66,67% · instalação 400, 2×30+1×30+1×0=90, 310, 344,44% (serviço não avisa)
	// coco 300, 10×20=200, 100, 50% · limão 100, sem custo · copo 50, 5×4=20, 30, 150% · kit 50, sem custo.
	// Custo total 610, lucro 790, margem 790÷610 = 129,51%.
	r := gerarRel(t, com, "/v1/relatorios/curva-abc-produtos"+base)
	esperado := []struct{ nome, classe, custo, lucro, margem, aviso string }{
		{"Arroz 5 kg", "A", "300.00", "200.00", "66.67", ""},
		{"Instalação", "A", "90.00", "310.00", "344.44", ""},
		{"Sabonete - Coco", "B", "200.00", "100.00", "50.00", ""},
		{"Sabonete - Limão", "B", "0.00", "100.00", "", "sem custo"},
		{"Copo", "C", "20.00", "30.00", "150.00", ""},
		{"Kit festa", "C", "0.00", "50.00", "", "sem custo"},
	}
	m := r.mapas()
	if r.Total != 6 || len(m) != 6 {
		t.Fatalf("linhas: %+v", r)
	}
	for i, e := range esperado {
		l := m[i]
		if l["nome"] != e.nome || l["classe"] != e.classe || l["custo"] != e.custo || l["lucro"] != e.lucro || l["margem"] != e.margem || l["aviso"] != e.aviso {
			t.Fatalf("produto %d: %+v, esperava %+v", i, l, e)
		}
	}
	if m[0]["margem_venda"] == "" || m[3]["margem_venda"] != "" {
		t.Fatalf("margem sobre venda: %+v", m)
	}
	if c := cartao(r, "Custo total"); c["valor"] != "610.00" || c["detalhe"] != "custo das vendas · Há itens sem custo" {
		t.Fatalf("cartão de custo: %+v", c)
	}
	if c := cartao(r, "Lucro"); c["valor"] != "790.00" || c["detalhe"] != "Markup 129,51% · Margem 56,43% · Há itens sem custo" {
		t.Fatalf("cartão de lucro: %+v", c)
	}
	if cs := cartoesABC(t, r); cs["Total"][0] != "1400.00" || cs["Curva A"][0] != "900.00" {
		t.Fatalf("as classes seguem o valor: %+v", cs)
	}
	// Ordenar por coluna de custo: a margem sem custo (nula) vai sempre para o fim, no ranking do valor.
	for _, o := range []struct {
		q     string
		nomes []string
	}{
		{"&sort=margem&order=desc", []string{"Instalação", "Copo", "Arroz 5 kg", "Sabonete - Coco", "Sabonete - Limão", "Kit festa"}},
		{"&sort=margem&order=asc", []string{"Sabonete - Coco", "Arroz 5 kg", "Copo", "Instalação", "Sabonete - Limão", "Kit festa"}},
		{"&sort=custo&order=desc", []string{"Arroz 5 kg", "Sabonete - Coco", "Instalação", "Copo", "Sabonete - Limão", "Kit festa"}},
		{"&sort=lucro&order=asc", []string{"Copo", "Kit festa", "Sabonete - Coco", "Sabonete - Limão", "Arroz 5 kg", "Instalação"}},
	} {
		if got := ordemMapas(gerarRel(t, com, "/v1/relatorios/curva-abc-produtos"+base+o.q), "nome"); !mesmaLista(got, o.nomes) {
			t.Fatalf("ordem %s: %v, esperava %v", o.q, got, o.nomes)
		}
	}
	// Só produtos: a instalação sai e o frete da venda 1002 (20) entra no rateio, então o valor é 1.020 e o lucro 500.
	if r = gerarRel(t, com, "/v1/relatorios/curva-abc-produtos"+base+"&tipo=produto"); cartao(r, "Custo total")["valor"] != "520.00" || cartao(r, "Lucro")["valor"] != "500.00" {
		t.Fatalf("só produtos: %+v", r.Cartoes)
	}

	// Devolução de 10 arroz (100) da venda 1001: tira o valor (400) e o custo devolvido (10×6=60).
	if _, err := h.db.Sys.Exec(context.Background(), `WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',100 FROM pedidos WHERE loja_id=$1 AND numero_venda=1001 RETURNING *)
 INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,10,100 FROM d`, x.lojaA, v.arroz); err != nil {
		t.Fatal(err)
	}
	if l := gerarRel(t, com, "/v1/relatorios/curva-abc-produtos"+base).mapas()[0]; l["custo"] != "300.00" {
		t.Fatalf("sem considerar devoluções: %+v", l)
	}
	r = gerarRel(t, com, "/v1/relatorios/curva-abc-produtos"+base+"&considerar_devolucoes=sim")
	if l := r.mapas()[0]; l["nome"] != "Arroz 5 kg" || l["custo"] != "240.00" || l["lucro"] != "160.00" || l["margem"] != "66.67" || cartao(r, "Custo total")["valor"] != "550.00" || cartao(r, "Lucro")["valor"] != "750.00" {
		t.Fatalf("com devoluções: %+v %+v", l, r.Cartoes)
	}

	// Curva de clientes: Serra 900 (custo 500 = 300+200 da 1001 e 0 da 1005), Beta 220 (20), Gama 220 (60).
	// Serra 400 e 80% · Beta 200 e 1.000% (limão sem custo: aviso) · Gama 160 e 266,67%. Total 580, 760 e 131,03%.
	r = gerarRel(t, com, "/v1/relatorios/curva-abc-clientes"+base)
	esperadoCli := []struct{ nome, custo, lucro, margem, aviso string }{
		{"Comercial Serra Ltda", "500.00", "400.00", "80.00", ""},
		{"Beta Silva", "20.00", "200.00", "1000.00", "sem custo"},
		{"Gama Souza", "60.00", "160.00", "266.67", ""},
	}
	m = r.mapas()
	if r.Total != 3 {
		t.Fatalf("clientes: %+v", r)
	}
	for i, e := range esperadoCli {
		l := m[i]
		if l["nome"] != e.nome || l["custo"] != e.custo || l["lucro"] != e.lucro || l["margem"] != e.margem || l["aviso"] != e.aviso {
			t.Fatalf("cliente %d: %+v, esperava %+v", i, l, e)
		}
	}
	if cartao(r, "Custo total")["valor"] != "580.00" || cartao(r, "Lucro")["valor"] != "760.00" || cartao(r, "Lucro")["detalhe"] != "Markup 131,03% · Margem 56,72% · Há itens sem custo" {
		t.Fatalf("cartões de clientes: %+v", r.Cartoes)
	}
	if got := ordemMapas(gerarRel(t, com, "/v1/relatorios/curva-abc-clientes"+base+"&sort=margem&order=desc"), "nome"); !mesmaLista(got, []string{"Beta Silva", "Gama Souza", "Comercial Serra Ltda"}) {
		t.Fatalf("clientes por margem: %v", got)
	}
	if got := ordemMapas(gerarRel(t, com, "/v1/relatorios/curva-abc-clientes"+base+"&sort=custo&order=asc"), "nome"); !mesmaLista(got, []string{"Beta Silva", "Gama Souza", "Comercial Serra Ltda"}) {
		t.Fatalf("clientes por custo: %v", got)
	}
	// Devolução de 100 e do custo de 10 arroz (60) na venda do Serra: 800, 440, 360 e 81,82%.
	r = gerarRel(t, com, "/v1/relatorios/curva-abc-clientes"+base+"&considerar_devolucoes=sim")
	if l := r.mapas()[0]; l["nome"] != "Comercial Serra Ltda" || l["valor_total"] != "800.00" || l["custo"] != "440.00" || l["lucro"] != "360.00" || l["margem"] != "81.82" {
		t.Fatalf("clientes com devoluções: %+v", l)
	}

	// Clientes que mais compram: as mesmas definições (ordem padrão: quantidade, depois valor).
	r = gerarRel(t, com, "/v1/relatorios/clientes-que-mais-compram"+base)
	m = r.mapas()
	for i, e := range esperadoCli {
		l := m[i]
		if l["cliente"] != e.nome || l["custo"] != e.custo || l["lucro"] != e.lucro || l["margem"] != e.margem || l["aviso"] != e.aviso {
			t.Fatalf("mais compram %d: %+v, esperava %+v", i, l, e)
		}
	}
	for _, o := range []struct {
		q     string
		nomes []string
	}{
		{"&sort=custo&order=desc", []string{"Comercial Serra Ltda", "Gama Souza", "Beta Silva"}},
		{"&sort=lucro&order=desc", []string{"Comercial Serra Ltda", "Beta Silva", "Gama Souza"}},
		{"&sort=margem&order=desc", []string{"Beta Silva", "Gama Souza", "Comercial Serra Ltda"}},
		{"&sort=margem&order=asc", []string{"Comercial Serra Ltda", "Gama Souza", "Beta Silva"}},
	} {
		if got := ordemMapas(gerarRel(t, com, "/v1/relatorios/clientes-que-mais-compram"+base+o.q), "cliente"); !mesmaLista(got, o.nomes) {
			t.Fatalf("mais compram %s: %v, esperava %v", o.q, got, o.nomes)
		}
	}
	r = gerarRel(t, com, "/v1/relatorios/clientes-que-mais-compram"+base+"&considerar_devolucoes=sim")
	if l := r.mapas()[0]; l["valor_total"] != "800.00" || l["custo"] != "440.00" || l["lucro"] != "360.00" {
		t.Fatalf("mais compram com devoluções: %+v", l)
	}
	if csv := com.do("GET", "/v1/relatorios/clientes-que-mais-compram/exportar?formato=csv&loja_id="+x.lojaA+"&de=2026-11-01&ate=2026-11-30", nil); !strings.Contains(strings.Split(string(csv.Body), "\n")[0], "Margem") {
		t.Fatalf("csv de quem vê custos: %q", csv.Body)
	}

	// Sem relatorios.custos.ver: nenhum campo de custo na resposta (nem coluna, nem cartão, nem JSON) e ordenar por
	// coluna de custo é 422. O restante do relatório é o mesmo.
	for _, id := range []string{"curva-abc-produtos", "curva-abc-clientes", "clientes-que-mais-compram"} {
		caminho := "/v1/relatorios/" + id + base
		res := sem.do("GET", caminho, nil)
		expect(t, res, 200)
		b := strings.ToLower(string(res.Body))
		for _, palavra := range []string{"custo", "lucro", "margem", "aviso"} {
			if strings.Contains(b, palavra) {
				t.Fatalf("%s: %q vazou para quem não vê custos: %s", id, palavra, b)
			}
		}
		for _, col := range []string{"custo", "lucro", "margem"} {
			expect(t, sem.do("GET", caminho+"&sort="+col, nil), 422)
			expect(t, sem.do("GET", caminho+"&colunas="+col, nil), 422)
			expect(t, com.do("GET", caminho+"&sort="+col, nil), 200)
		}
		exp := sem.do("GET", "/v1/relatorios/"+id+"/exportar?formato=csv&loja_id="+x.lojaA+"&de=2026-11-01&ate=2026-11-30", nil)
		expect(t, exp, 200)
		if s := strings.ToLower(string(exp.Body)); strings.Contains(s, "custo") || strings.Contains(s, "lucro") || strings.Contains(s, "margem") {
			t.Fatalf("%s: csv com custo: %q", id, exp.Body)
		}
	}
	if r = gerarRel(t, sem, "/v1/relatorios/curva-abc-produtos"+base); len(r.Cartoes) != 4 || r.Total != 6 || r.mapas()[0]["nome"] != "Arroz 5 kg" || r.mapas()[0]["valor_total"] != "500.00" {
		t.Fatalf("sem custos: %+v", r)
	}
	res := sem.do("GET", "/v1/relatorios", nil)
	expect(t, res, 200)
	if b := strings.ToLower(string(res.Body)); strings.Contains(b, `"id":"custo"`) || strings.Contains(b, `"id":"lucro"`) || strings.Contains(b, `"id":"margem"`) {
		t.Fatalf("catálogo mostra colunas de custo: %s", b)
	}

	// MCP: o mesmo service. A chave mcp:read não inclui relatorios.custos.ver (como no R-02 e no R-03), então o agente
	// recebe o mesmo relatório de quem não vê custos, sem nenhum campo de custo, mesmo que a chave seja de um administrador.
	s := h.sessaoMCP(t, x.admin)
	filtros := map[string]string{"loja_id": x.lojaA, "de": "2026-11-01", "ate": "2026-11-30"}
	for _, id := range []string{"curva-abc-produtos", "curva-abc-clientes", "clientes-que-mais-compram"} {
		pm, err := s.CallTool(context.Background(), mcpGerar(id, filtros))
		if err != nil || pm.IsError {
			t.Fatalf("%s: %v %v", id, err, textoMCP(pm))
		}
		var viaHTTP, viaMCP relResp
		sem.do("GET", "/v1/relatorios/"+id+base, nil).JSON(&viaHTTP)
		if err := json.Unmarshal([]byte(textoMCP(pm)), &viaMCP); err != nil {
			t.Fatal(err)
		}
		a, b := viaMCP.mapas(), viaHTTP.mapas()
		if len(a) != len(b) || len(a) == 0 || a[0]["valor_total"] != b[0]["valor_total"] || len(viaMCP.Cartoes) != len(viaHTTP.Cartoes) {
			t.Fatalf("%s: MCP %+v e HTTP %+v diferem", id, a, b)
		}
		if tx := strings.ToLower(textoMCP(pm)); strings.Contains(tx, "custo") || strings.Contains(tx, "lucro") || strings.Contains(tx, "margem") || strings.Contains(tx, "aviso") {
			t.Fatalf("%s: custo vazou pelo MCP: %s", id, tx)
		}
		if em, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": id, "filtros": filtros, "ordenar": "custo"}}); !em.IsError {
			t.Fatalf("%s: ordenar por custo pelo MCP devia falhar", id)
		}
	}
	if pm, _ := s.CallTool(context.Background(), mcpGerar("clientes-que-mais-compram", map[string]string{"ordenar_por": "custo"})); !pm.IsError {
		t.Fatalf("ordenar_por=custo devia falhar: %v", textoMCP(pm))
	}
}

func TestRelatoriosClientesQueMaisCompramOrdemPadrao(t *testing.T) {
	h := setup(t)
	d := montarABC(t, h, "R06 ordem padrão")
	x := d.x
	base := "?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	// Gama ganha mais duas vendas pequenas (10 cada): 3 vendas e 240; Serra tem 2 vendas e 900; Beta, 1 venda e 220.
	for _, num := range []int{1006, 1007} {
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,data_venda,total,total_produtos,total_servicos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',$2,$3,$4,'2026-11-08',10,0,10,0,gen_random_uuid()::text FROM lojas WHERE id=$1`, x.lojaA, num, d.v.sitVen["Concretizada"], d.gama); err != nil {
			t.Fatal(err)
		}
	}
	// Padrão (Quantidade): Gama 3, Serra 2, Beta 1. Por valor total: Serra 900, Gama 240, Beta 220.
	r := gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base)
	if got := ordemMapas(r, "cliente"); !mesmaLista(got, []string{"Gama Souza", "Comercial Serra Ltda", "Beta Silva"}) || ordemMapas(r, "quantidade")[0] != "3" || ordemMapas(r, "valor_total")[0] != "240.00" {
		t.Fatalf("ordem padrão: %v %v", got, r.mapas())
	}
	if got := ordemMapas(gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base+"&ordenar_por=valor_total"), "cliente"); !mesmaLista(got, []string{"Comercial Serra Ltda", "Gama Souza", "Beta Silva"}) {
		t.Fatalf("por valor total: %v", got)
	}
	if got := ordemMapas(gerarRel(t, x.admin, "/v1/relatorios/clientes-que-mais-compram"+base+"&sort=valor_total&order=desc"), "cliente"); !mesmaLista(got, []string{"Comercial Serra Ltda", "Gama Souza", "Beta Silva"}) {
		t.Fatalf("sort por valor total: %v", got)
	}
	// O «Ordenar por» do filtro começa em Quantidade, como a ordem padrão do relatório.
	res := x.admin.do("GET", "/v1/relatorios", nil)
	expect(t, res, 200)
	var cat []struct {
		ID          string `json:"id"`
		OrdemPadrao string `json:"ordem_padrao"`
		OrdemDesc   bool   `json:"ordem_desc"`
		Filtros     []struct {
			ID     string `json:"id"`
			Opcoes []struct {
				Valor string `json:"valor"`
			} `json:"opcoes"`
		} `json:"filtros"`
	}
	res.JSON(&cat)
	achou := false
	for _, rel := range cat {
		if rel.ID != "clientes-que-mais-compram" {
			continue
		}
		for _, f := range rel.Filtros {
			if f.ID == "ordenar_por" {
				achou = true
				if len(f.Opcoes) != 2 || f.Opcoes[0].Valor != "quantidade" || rel.OrdemPadrao != "quantidade" || !rel.OrdemDesc {
					t.Fatalf("ordenar_por: %+v ordem %q", f.Opcoes, rel.OrdemPadrao)
				}
			}
		}
	}
	if !achou {
		t.Fatal("filtro ordenar_por não encontrado")
	}
}
