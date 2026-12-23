package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// R-03: Produtos vendidos, Itens vendidos e Serviços prestados.

type grupoRel struct {
	Titulo     string     `json:"titulo"`
	Subtitulo  string     `json:"subtitulo"`
	Itens      int        `json:"itens"`
	Quantidade string     `json:"quantidade"`
	Total      string     `json:"total"`
	Linhas     [][]string `json:"linhas"`
}

func gerarGrupos(t *testing.T, c *client, path string) (relResp, []grupoRel) {
	t.Helper()
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	var out relResp
	r.JSON(&out)
	var g struct {
		Grupos []grupoRel `json:"grupos"`
	}
	r.JSON(&g)
	return out, g.Grupos
}

// linhaPor devolve a linha do relatório como mapa id da coluna → valor.
func (r relResp) mapas() []map[string]string {
	var out []map[string]string
	for _, l := range r.linhas() {
		m := map[string]string{}
		for i, c := range r.Blocos[0].Colunas {
			m[c.ID] = l[i]
		}
		out = append(out, m)
	}
	return out
}

func cartao(r relResp, rotulo string) map[string]any {
	for _, c := range r.Cartoes {
		if c["rotulo"] == rotulo {
			return c
		}
	}
	return nil
}

func TestRelatoriosProdutosItensServicos(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R03")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Mesmos dados nas duas lojas. Venda 901: arroz 3×10 (custo 4), sabonete Coco 2×20 (sem custo) e a instalação 1×30,
	// subtotal 100, frete 10, total 110. Venda 902, sem cliente: arroz 2×10 (custo 4), total 20.
	for _, loja := range []string{x.lojaA, x.lojaB} {
		exec(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,cliente_id,data_venda,total,total_produtos,total_servicos,frete,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',901,$2,$3,'2026-11-08',110,70,30,10,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, v.sitVen["Concretizada"], v.cliente)
		exec(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',902,$2,'2026-11-09',20,20,gen_random_uuid()::text FROM lojas WHERE id=$1`, loja, v.sitVen["Concretizada"])
		for _, it := range []struct {
			num                    int
			ordem                  int
			item, tipo             string
			qtd, valor, sub, custo string
		}{{901, 1, v.arroz, "produto", "3", "10", "30", "4"}, {901, 2, v.coco, "produto", "2", "20", "40", "0"}, {901, 3, v.servico, "servico", "1", "30", "30", "0"}, {902, 1, v.arroz, "produto", "2", "10", "20", "4"}} {
			exec(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal,custo_unit)
 SELECT tenant_id,id,$3,$4,$5,$6,$7,$8,$9 FROM pedidos WHERE loja_id=$1 AND numero_venda=$2`, loja, it.num, it.ordem, it.item, it.tipo, it.qtd, it.valor, it.sub, it.custo)
		}
	}
	base := "?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	// u: só a loja A e sem relatorios.custos.ver
	u := usuarioComLojas(t, h, x.admin, "R03 Loja A", []string{"relatorios.vendas.ver", "vendas.vendas.ver"}, []string{x.lojaA})

	// Produtos vendidos: arroz 5 un (3 + 2), sabonete 2 un; ordem padrão por quantidade, do maior para o menor.
	r := gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base)
	m := r.mapas()
	if r.Total != 2 || len(m) != 2 || m[0]["quantidade"] != "5" || m[1]["quantidade"] != "2" {
		t.Fatalf("produtos: %+v", r)
	}
	// Arroz com frete: valor 53 = 30+3 (frete 30%) + 20; custo 5×4 = 20; custo médio 4; lucro 33; valor médio 10,60.
	if a := m[0]; a["custo_total"] != "20.00" || a["custo_medio"] != "4.00" || a["valor_total"] != "53.00" || a["lucro"] != "33.00" || a["aviso"] != "" || !strings.Contains(a["produto"], "Arroz") {
		t.Fatalf("arroz: %+v", a)
	}
	if s := m[1]; s["valor_total"] != "44.00" || s["aviso"] != "sem custo" || s["lucro"] != "44.00" {
		t.Fatalf("sabonete: %+v", s)
	}
	if c := cartao(r, "Quantidade"); c["valor"] != "7" {
		t.Fatalf("cartão quantidade: %+v", r.Cartoes)
	}
	if c := cartao(r, "Custo total"); c["valor"] != "20.00" {
		t.Fatalf("custo total: %+v", r.Cartoes)
	}
	if c := cartao(r, "Valor total"); c["valor"] != "97.00" {
		t.Fatalf("valor total: %+v", r.Cartoes)
	}
	if c := cartao(r, "Lucro"); c["valor"] != "77.00" || !strings.Contains(c["detalhe"].(string), "sem custo") {
		t.Fatalf("lucro: %+v", r.Cartoes)
	}
	// Ordenação explícita e sem frete.
	r = gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&sort=produto&order=desc&considerar_frete=nao")
	if m = r.mapas(); !strings.Contains(m[0]["produto"], "Sabonete") || m[1]["valor_total"] != "50.00" {
		t.Fatalf("sem frete: %+v", m)
	}
	// Devolução de 1 arroz (valor 10) da venda 901.
	exec(`WITH d AS (INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,valor) SELECT gen_random_uuid(),tenant_id,loja_id,1,id,'devolucao','estorno',10 FROM pedidos WHERE loja_id=$1 AND numero_venda=901 RETURNING *)
 INSERT INTO devolucao_itens(tenant_id,devolucao_id,ordem,pedido_ordem,item_id,quantidade,valor) SELECT tenant_id,id,1,1,$2,1,10 FROM d`, x.lojaA, v.arroz)
	r = gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&considerar_devolucoes=sim")
	if m = r.mapas(); m[0]["quantidade"] != "4" || m[0]["custo_total"] != "16.00" || m[0]["valor_total"] != "43.00" {
		t.Fatalf("devoluções: %+v", m)
	}
	// Quem não tem relatorios.custos.ver não recebe custo, lucro nem aviso, nas colunas e nos cartões.
	r = gerarRel(t, u, "/v1/relatorios/produtos-vendidos"+base)
	if r.Total != 2 || len(r.Cartoes) != 2 || cartao(r, "Custo total") != nil || cartao(r, "Lucro") != nil {
		t.Fatalf("sem permissão de custos: %+v", r)
	}
	for _, c := range r.Blocos[0].Colunas {
		if c.ID == "custo_medio" || c.ID == "custo_total" || c.ID == "lucro" || c.ID == "aviso" {
			t.Fatalf("coluna de custo vazou: %s", c.ID)
		}
	}
	if b := string(u.do("GET", "/v1/relatorios/produtos-vendidos"+base, nil).Body); strings.Contains(b, "sem custo") || strings.Contains(b, "Custo") {
		t.Fatalf("custo vazou: %s", b)
	}
	expect(t, u.do("GET", "/v1/relatorios/produtos-vendidos"+base+"&colunas=custo_total", nil), 422)
	expect(t, u.do("GET", "/v1/relatorios/produtos-vendidos"+base+"&sort=lucro", nil), 422)

	// Duas lojas: o administrador soma as duas; quem só tem a loja A não vê a B.
	if r = gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos?loja_id=todas&de=2026-11-01&ate=2026-11-30&considerar_devolucoes=nao"); cartao(r, "Quantidade")["valor"] != "14" {
		t.Fatalf("todas as lojas: %+v", r.Cartoes)
	}
	if r = gerarRel(t, u, "/v1/relatorios/produtos-vendidos?loja_id=todas&de=2026-11-01&ate=2026-11-30"); cartao(r, "Quantidade")["valor"] != "7" {
		t.Fatalf("lojas do usuário: %+v", r.Cartoes)
	}
	expect(t, u.do("GET", "/v1/relatorios/produtos-vendidos?loja_id="+x.lojaB, nil), 403)

	// Filtros: produto, tipo, vendedor/cliente inexistentes (422) e filtros de outro relatório (422).
	if gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&item_id="+v.arroz).Total != 1 {
		t.Fatal("filtro de produto")
	}
	if gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&cliente_id="+v.cliente).Total != 2 {
		t.Fatal("filtro de cliente")
	}
	if gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&tipo=servico").Total != 0 {
		t.Fatal("filtro de tipo")
	}
	var grupo struct{ ID string }
	g := x.admin.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Grãos"})
	expect(t, g, 201)
	grupo.ID = g.M()["id"].(string)
	if gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&grupo_id="+grupo.ID).Total != 0 {
		t.Fatal("filtro de grupo")
	}
	exec(`UPDATE itens SET grupo_id=$1 WHERE id=$2`, grupo.ID, v.arroz)
	if gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&grupo_id="+grupo.ID).Total != 1 {
		t.Fatal("filtro de grupo com produto")
	}
	// Grupos aninhados em três níveis (a API aceita pai de pai): o filtro do avô acha o produto do neto.
	avo := grupo.ID
	p := x.admin.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Pai", "pai_id": avo})
	expect(t, p, 201)
	pai := p.M()["id"].(string)
	n := x.admin.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Neto", "pai_id": pai})
	expect(t, n, 201)
	neto := n.M()["id"].(string)
	exec(`UPDATE itens SET grupo_id=$1 WHERE id=$2`, neto, v.arroz)
	for _, g := range []string{avo, pai} {
		if gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&grupo_id="+g).Total != 1 {
			t.Fatalf("filtro de grupo aninhado %s", g)
		}
	}
	if gerarRel(t, x.admin, "/v1/relatorios/produtos-vendidos"+base+"&grupo_id="+neto).Total != 1 {
		t.Fatal("filtro de grupo neto")
	}
	exec(`UPDATE itens SET grupo_id=$1 WHERE id=$2`, grupo.ID, v.arroz)
	zero := "00000000-0000-0000-0000-000000000001"
	for _, f := range []string{"grupo_id", "fornecedor_id", "item_id", "cliente_id", "vendedor_id", "situacao_id", "canal_id", "centro_custo_id"} {
		expect(t, x.admin.do("GET", "/v1/relatorios/produtos-vendidos"+base+"&"+f+"="+zero, nil), 422)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/produtos-vendidos"+base+"&item_id="+v.servico, nil), 422) // serviço não é produto
	expect(t, x.admin.do("GET", "/v1/relatorios/produtos-vendidos"+base+"&agrupar=venda", nil), 422)
	expect(t, x.admin.do("GET", "/v1/relatorios/produtos-vendidos"+base+"&forma_id="+v.formaDinheiro, nil), 422)

	// Serviços prestados: só a instalação, sem frete (30), e sem os filtros de produto.
	r = gerarRel(t, x.admin, "/v1/relatorios/servicos-prestados"+base)
	if m = r.mapas(); r.Total != 1 || m[0]["produto"] != "Instalação" || m[0]["quantidade"] != "1" || m[0]["valor_total"] != "30.00" || m[0]["lucro"] != "30.00" {
		t.Fatalf("serviços: %+v", r)
	}
	if c := cartao(r, "Quantidade"); c["valor"] != "1" || c["detalhe"] != "serviços prestados no período" {
		t.Fatalf("cartão serviços: %+v", r.Cartoes)
	}
	if gerarRel(t, x.admin, "/v1/relatorios/servicos-prestados"+base+"&servico_id="+v.servico).Total != 1 {
		t.Fatal("filtro de serviço")
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/servicos-prestados"+base+"&grupo_id="+grupo.ID, nil), 422)
	expect(t, x.admin.do("GET", "/v1/relatorios/servicos-prestados"+base+"&considerar_frete=nao", nil), 422)
	expect(t, x.admin.do("GET", "/v1/relatorios/servicos-prestados"+base+"&servico_id="+v.arroz, nil), 422)
	expect(t, u.do("GET", "/v1/relatorios/servicos-prestados?loja_id="+x.lojaB, nil), 403)

	// Itens vendidos por cliente (padrão): ordem alfabética sem distinguir caixa, resumo no cabeçalho.
	// Desconta a devolução? Não: este relatório não tem «considerar devoluções» (422).
	expect(t, x.admin.do("GET", "/v1/relatorios/itens-vendidos"+base+"&considerar_devolucoes=sim", nil), 422)
	expect(t, x.admin.do("GET", "/v1/relatorios/itens-vendidos"+base+"&considerar_frete=nao", nil), 422)
	r, gr := gerarGrupos(t, x.admin, "/v1/relatorios/itens-vendidos"+base)
	if r.Total != 2 || len(gr) != 2 || len(r.linhas()) != 0 {
		t.Fatalf("itens por cliente: %+v %+v", r, gr)
	}
	if gr[0].Titulo != "Comercial Serra Ltda" || gr[0].Itens != 3 || gr[0].Quantidade != "6" || gr[0].Total != "100.00" || len(gr[0].Linhas) != 3 {
		t.Fatalf("grupo cliente: %+v", gr[0])
	}
	if gr[1].Titulo != "Consumidor" || gr[1].Itens != 1 || gr[1].Quantidade != "2" || gr[1].Total != "20.00" {
		t.Fatalf("grupo consumidor: %+v", gr[1])
	}
	// colunas padrão: Data, Nº da venda, Produto, Quantidade, Valor unitário, Valor total
	if l := gr[0].Linhas[0]; len(l) != 6 || l[0] != "2026-11-08" || l[1] != "901" || l[3] != "3" || l[4] != "10.00" || l[5] != "30.00" {
		t.Fatalf("linha do grupo: %v", gr[0].Linhas)
	}
	// Os grupos fecham com o Relatório de vendas sem frete (Itens vendidos não leva frete).
	vendasSemFrete := gerarRel(t, x.admin, "/v1/relatorios/vendas"+base+"&considerar_frete=nao")
	if cartao(vendasSemFrete, "Valor total")["valor"] != "120.00" || gr[0].Total != "100.00" {
		t.Fatalf("vendas: %+v", vendasSemFrete.Cartoes)
	}
	// Por venda: da maior para a menor, com a data e o cliente.
	_, gr = gerarGrupos(t, x.admin, "/v1/relatorios/itens-vendidos"+base+"&agrupar=venda")
	if len(gr) != 2 || gr[0].Titulo != "Venda 902" || gr[0].Subtitulo != "09/11/2026 · Consumidor" || gr[1].Titulo != "Venda 901" || gr[1].Subtitulo != "08/11/2026 · Comercial Serra Ltda" || gr[1].Total != "100.00" {
		t.Fatalf("itens por venda: %+v", gr)
	}
	// Páginas contam grupos.
	r, gr = gerarGrupos(t, x.admin, "/v1/relatorios/itens-vendidos"+base+"&per_page=1&page=2")
	if r.Total != 2 || len(gr) != 1 || gr[0].Titulo != "Consumidor" {
		t.Fatalf("página de grupos: %+v %+v", r, gr)
	}
	// Colunas opcionais e filtros (produto: arroz; cliente).
	_, gr = gerarGrupos(t, x.admin, "/v1/relatorios/itens-vendidos"+base+"&colunas=produto,cliente,vendedor,loja,codigo,barras&item_id="+v.arroz)
	if len(gr) != 2 || len(gr[0].Linhas[0]) != 6 || gr[0].Itens != 1 {
		t.Fatalf("filtro e colunas: %+v", gr)
	}
	// Exportação: uma linha por item, na ordem dos grupos.
	csv := x.admin.do("GET", "/v1/relatorios/itens-vendidos/exportar?formato=csv&loja_id="+x.lojaA+"&de=2026-11-01&ate=2026-11-30&colunas=cliente,produto,valor_total", nil)
	expect(t, csv, 200)
	linhas := strings.Split(strings.TrimSpace(string(csv.Body)), "\n")
	if len(linhas) != 5 || !strings.Contains(linhas[1], "Comercial Serra") || !strings.Contains(linhas[4], "Consumidor") {
		t.Fatalf("csv itens: %q", linhas)
	}
	pv := x.admin.do("GET", "/v1/relatorios/produtos-vendidos/exportar?formato=xlsx&loja_id="+x.lojaA+"&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, pv, 200)
	// Loja e permissão: u só vê a loja A; sem permissão de vendas o relatório não existe no catálogo.
	if _, gr = gerarGrupos(t, u, "/v1/relatorios/itens-vendidos?loja_id=todas&de=2026-11-01&ate=2026-11-30"); len(gr) != 2 || gr[0].Total != "100.00" {
		t.Fatalf("itens do usuário da loja A: %+v", gr)
	}
	expect(t, u.do("GET", "/v1/relatorios/itens-vendidos?loja_id="+x.lojaB, nil), 403)
	sem := usuarioComLojas(t, h, x.admin, "R03 Sem Perm", []string{"cadastros.clientes.ver"}, []string{x.lojaA})
	for _, id := range []string{"produtos-vendidos", "itens-vendidos", "servicos-prestados"} {
		expect(t, sem.do("GET", "/v1/relatorios/"+id, nil), 403)
		if ids := idsCatalogo(t, sem); strings.Contains(strings.Join(ids, ","), id) {
			t.Fatalf("catálogo mostrou %s", id)
		}
		if ids := idsCatalogo(t, x.admin); !strings.Contains(strings.Join(ids, ","), id) {
			t.Fatalf("catálogo do administrador sem %s", id)
		}
	}
	// Outra empresa não vê nada.
	outro, _ := h.empresa("R03 outra empresa")
	for _, id := range []string{"produtos-vendidos", "itens-vendidos", "servicos-prestados"} {
		if o := gerarRel(t, outro, "/v1/relatorios/"+id+"?loja_id=todas&de=2026-11-01&ate=2026-11-30"); o.Total != 0 || (len(o.Cartoes) > 0 && cartao(o, "Quantidade")["valor"] != "0") {
			t.Fatalf("%s vazou entre empresas: %+v", id, o)
		}
	}
	// O mesmo id de outra empresa (cliente da empresa A) no filtro da empresa B é recusado.
	expect(t, outro.do("GET", "/v1/relatorios/produtos-vendidos?cliente_id="+v.cliente, nil), 422)
}

func TestRelatoriosProdutosVendidosMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("R03 MCP")
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), mcpGerar("produtos-vendidos", map[string]string{"de": "2026-11-01", "ate": "2026-11-30"}))
	if err != nil || res.IsError {
		t.Fatalf("gerar_relatorio: %v %v", err, textoMCP(res))
	}
	var out relResp
	if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil || out.Total != 0 {
		t.Fatalf("saída: %v %s", err, textoMCP(res))
	}
	if res, _ = s.CallTool(context.Background(), mcpGerar("itens-vendidos", map[string]string{"agrupar": "venda"})); res.IsError || !strings.Contains(textoMCP(res), `"grupos":[]`) {
		t.Fatalf("itens-vendidos: %v", textoMCP(res))
	}
	if res, _ = s.CallTool(context.Background(), mcpGerar("servicos-prestados", map[string]string{"considerar_frete": "sim"})); !res.IsError {
		t.Fatalf("filtro não aceito devia falhar: %v", textoMCP(res))
	}
}

func mcpGerar(id string, filtros map[string]string) *mcp.CallToolParams {
	return &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": id, "filtros": filtros}}
}
