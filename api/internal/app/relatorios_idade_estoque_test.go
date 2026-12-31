package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// EST-07: Idade do estoque e Estoque parado.

// cenarioIdade monta produtos com a última entrada e a última venda em dias exatos de hoje (Brasília), nas bordas das faixas.
func cenarioIdade(t *testing.T, h *harness, x cenarioLojas) (v cenarioVenda, nomeAlvo map[string]string) {
	t.Helper()
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	v = montarVendas(t, x.admin)
	// Arroz (saldo 8), Sabonete Coco (3) e Limão (4), Copo (8) vêm do cenário; Kit festa não tem movimento nem saldo.
	extra := func(nome, atual string) string {
		r := x.admin.do("POST", "/v1/produtos", produto(v.b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": v.b.loja, "minimo": "0", "maximo": "0", "atual": atual}}}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	velho180, antigo181, semSaldo := extra("Velho 180", "8"), extra("Antigo 181", "8"), extra("Sem saldo", "0")
	entrada := func(item string, dias int) {
		exec(`UPDATE estoque_movimentos SET created_at = (((now() AT TIME ZONE 'America/Sao_Paulo')::date - $2::int + time '12:00') AT TIME ZONE 'America/Sao_Paulo') WHERE item_id = $1`, item, dias)
	}
	entrada(v.arroz, 30)
	entrada(v.coco, 31)
	entrada(v.limao, 90)
	entrada(v.copo, 91)
	entrada(velho180, 180)
	entrada(antigo181, 181)
	entrada(semSaldo, 400)
	// Kit festa: com saldo e sem nenhum movimento de entrada (estoque legado).
	exec(`DELETE FROM estoque_movimentos WHERE item_id = $1`, v.kit)
	exec(`INSERT INTO item_lojas(tenant_id,item_id,loja_id,atual) SELECT tenant_id,id,$2,5 FROM itens WHERE id=$1 ON CONFLICT (item_id,loja_id) DO UPDATE SET atual=5`, v.kit, v.b.loja)
	// Vendas efetivadas: arroz ontem, sabonete Coco há 90 dias, sabonete Limão há 89.
	n := 1000
	venda := func(item string, dias int) {
		n++
		exec(`INSERT INTO pedidos(id,tenant_id,loja_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
 SELECT gen_random_uuid(),tenant_id,id,'venda',$2,$3,(now() AT TIME ZONE 'America/Sao_Paulo')::date - $4::int,10,10,gen_random_uuid()::text FROM lojas WHERE id=$1`, v.b.loja, n, v.sitVen["Concretizada"], dias)
		exec(`INSERT INTO pedido_itens(tenant_id,pedido_id,ordem,item_id,tipo,quantidade,valor_unit,subtotal,custo_unit)
 SELECT tenant_id,id,1,$3,'produto',1,10,10,4 FROM pedidos WHERE loja_id=$1 AND numero_venda=$2`, v.b.loja, n, item)
	}
	// Ajuste positivo de hoje no arroz: corrige o saldo (9) mas não zera a idade (continua a entrada de 30 dias atrás).
	exec(`INSERT INTO estoque_movimentos(id,tenant_id,loja_id,item_id,tipo,quantidade,saldo_apos,custo_unit,origem) SELECT gen_random_uuid(),tenant_id,$2,id,'entrada',1,9,12,'ajuste' FROM itens WHERE id=$1`, v.arroz, v.b.loja)
	exec(`UPDATE item_lojas SET atual = 9 WHERE item_id = $1 AND loja_id = $2`, v.arroz, v.b.loja)
	venda(v.arroz, 1)
	venda(v.coco, 90)
	venda(v.limao, 89)
	return v, map[string]string{}
}

func linhasPorProduto(m []map[string]string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, l := range m {
		out[l["produto"]] = l
	}
	return out
}

func TestRelatorioIdadeEstoque(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "EST07I")
	v, _ := cenarioIdade(t, h, x)
	cols := "&colunas=codigo,produto,loja,saldo,custo_unit,valor,ultima_entrada,dias,faixa"

	g := gerarRel(t, x.admin, "/v1/relatorios/idade-estoque?sort=dias&order=asc"+cols)
	m := linhasPorProduto(g.mapas())
	// sem saldo não entra; Kit festa (sem entrada) entra; as demais caem nas faixas pelas bordas 30/31, 90/91 e 180/181
	if g.Total != 7 || len(m) != 7 || m["Sem saldo"] != nil {
		t.Fatalf("linhas: total %d %v", g.Total, m)
	}
	casos := []struct{ produto, dias, faixa string }{
		{"Arroz 5 kg", "30", "0 a 30 dias"}, {"Sabonete · Coco", "31", "31 a 60 dias"}, {"Sabonete · Limão", "90", "61 a 90 dias"},
		{"Copo", "91", "91 a 180 dias"}, {"Velho 180", "180", "91 a 180 dias"}, {"Antigo 181", "181", "Mais de 180 dias"}, {"Kit festa", "", "Sem entrada"},
	}
	for _, c := range casos {
		if l := m[c.produto]; l == nil || l["dias"] != c.dias || l["faixa"] != c.faixa {
			t.Errorf("%s: %+v (queria %s dias, %s)", c.produto, l, c.dias, c.faixa)
		}
	}
	// arroz: saldo 9 (8 + ajuste) × custo 12 = 108,00; o kit sem entrada não tem data
	if a := m["Arroz 5 kg"]; a["saldo"] != "9" || a["custo_unit"] != "12.00" || a["valor"] != "108.00" || a["ultima_entrada"] == "" {
		t.Errorf("arroz: %+v", a)
	}
	if k := m["Kit festa"]; k["ultima_entrada"] != "" {
		t.Errorf("kit: %+v", k)
	}
	for faixa, n := range map[string]string{"0 a 30 dias": "1", "31 a 60 dias": "1", "61 a 90 dias": "1", "91 a 180 dias": "2", "Mais de 180 dias": "1", "Sem entrada": "1"} {
		if c := cartao(g, faixa); c == nil || c["valor"] != n {
			t.Errorf("cartão %s: %+v", faixa, c)
		}
	}
	if cartao(g, "Valor em estoque") == nil {
		t.Errorf("sem o cartão de valor para quem vê custo: %+v", g.Cartoes)
	}

	// ordem padrão: o mais velho primeiro, o sem entrada na frente; ordenação e paginação
	g = gerarRel(t, x.admin, "/v1/relatorios/idade-estoque?colunas=produto,dias")
	if p := g.coluna(0); p[0] != "Kit festa" || p[1] != "Antigo 181" {
		t.Errorf("ordem padrão: %v", p)
	}
	g = gerarRel(t, x.admin, "/v1/relatorios/idade-estoque?colunas=produto&sort=produto&order=asc&per_page=3&page=2")
	// em ordem alfabética: Antigo 181, Arroz 5 kg, Copo | Kit festa, Sabonete · Coco, Sabonete · Limão | Velho 180
	if p := g.coluna(0); g.Total != 7 || len(p) != 3 || p[0] != "Kit festa" || p[2] != "Sabonete · Limão" {
		t.Errorf("página 2: total %d %v", g.Total, p)
	}

	// filtro de grupo e de fornecedor de outra empresa é recusado
	o, _ := h.empresa("EST07I Outra")
	r := o.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Grupo alheio"})
	expect(t, r, 201)
	expect(t, x.admin.do("GET", "/v1/relatorios/idade-estoque?grupo_id="+r.M()["id"].(string), nil), 422)
	// a outra empresa não enxerga nada
	if n := gerarRel(t, o, "/v1/relatorios/idade-estoque").Total; n != 0 {
		t.Errorf("outra empresa vê %d linhas", n)
	}

	// sem relatorios.custos.ver: sem custo (colunas e cartões); só as lojas do usuário
	outra := x.lojaA
	if v.b.loja == x.lojaA {
		outra = x.lojaB
	}
	perms := []string{"relatorios.estoque.ver", "itens.produtos.ver"}
	u := usuarioComLojas(t, h, x.admin, "EST07I Sem Custo", perms, []string{v.b.loja})
	g = gerarRel(t, u, "/v1/relatorios/idade-estoque")
	if g.Total != 7 || cartao(g, "Valor em estoque") != nil {
		t.Fatalf("sem custos: %+v", g.Cartoes)
	}
	for _, col := range g.Blocos[0].Colunas {
		if col.ID == "custo_unit" || col.ID == "valor" {
			t.Errorf("coluna de custo vazou: %s", col.ID)
		}
	}
	if c := cartao(g, "0 a 30 dias"); c == nil || strings.Contains(c["detalhe"].(string), "R$") {
		t.Errorf("valor vazou no cartão: %+v", c)
	}
	expect(t, u.do("GET", "/v1/relatorios/idade-estoque?colunas=produto,valor", nil), 422)
	u2 := usuarioComLojas(t, h, x.admin, "EST07I Outra Loja", perms, []string{outra})
	ehProblema403(t, u2.do("GET", "/v1/relatorios/idade-estoque?loja_id="+v.b.loja, nil), "idade da outra loja")
	if n := gerarRel(t, u2, "/v1/relatorios/idade-estoque?loja_id=todas").Total; n != 0 {
		t.Errorf("a loja sem estoque mostrou %d linhas", n)
	}
	expect(t, usuarioComLojas(t, h, x.admin, "EST07I So Itens", []string{"itens.produtos.ver"}, []string{v.b.loja}).do("GET", "/v1/relatorios/idade-estoque", nil), 403)
}

func TestRelatorioEstoqueParado(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "EST07P")
	v, _ := cenarioIdade(t, h, x)
	cols := "&colunas=produto,saldo,valor,ultima_venda,ultima_entrada,dias"

	// padrão 90 dias: vendido ontem (arroz) e há 89 dias (Limão) não são parados; há 90 dias (Coco) é; sem venda vale a entrada
	// (Copo 91, Velho 180, Antigo 181); sem venda e sem entrada (Kit) é parado; sem saldo não entra
	g := gerarRel(t, x.admin, "/v1/relatorios/estoque-parado?sort=dias&order=asc"+cols)
	m := linhasPorProduto(g.mapas())
	if g.Total != 5 || m["Arroz 5 kg"] != nil || m["Sabonete · Limão"] != nil || m["Sem saldo"] != nil {
		t.Fatalf("parados: total %d %v", g.Total, m)
	}
	for produto, dias := range map[string]string{"Sabonete · Coco": "90", "Copo": "91", "Velho 180": "180", "Antigo 181": "181", "Kit festa": ""} {
		if l := m[produto]; l == nil || l["dias"] != dias {
			t.Errorf("%s: %+v (queria %q dias)", produto, l, dias)
		}
	}
	if c := m["Copo"]; c["valor"] != "96.00" || c["ultima_venda"] != "" || c["ultima_entrada"] == "" {
		t.Errorf("copo: %+v", c)
	}
	if c := m["Sabonete · Coco"]; c["ultima_venda"] == "" {
		t.Errorf("coco sem última venda: %+v", c)
	}
	if c := cartao(g, "Itens sem giro"); c == nil || c["valor"] != "5" {
		t.Errorf("cartão de itens: %+v", g.Cartoes)
	}
	// valor imobilizado: Coco 3 + Copo 8 + Velho 8 + Antigo 8 (todos a 12,00) + Kit 5 × 12 = 32 × 12 = 384
	if c := cartao(g, "Valor imobilizado"); c == nil || c["valor"] != "384.00" {
		t.Errorf("valor imobilizado: %+v", g.Cartoes)
	}

	// N maior ou menor muda o corte: 91 tira o Coco; 30 põe o Limão (89); arroz (1 dia) nunca entra com N ≥ 2
	if n := gerarRel(t, x.admin, "/v1/relatorios/estoque-parado?dias_parado=91").Total; n != 4 {
		t.Errorf("91 dias: %d", n)
	}
	if m = linhasPorProduto(gerarRel(t, x.admin, "/v1/relatorios/estoque-parado?dias_parado=30"+cols).mapas()); len(m) != 6 || m["Sabonete · Limão"] == nil || m["Arroz 5 kg"] != nil {
		t.Errorf("30 dias: %v", m)
	}
	if n := gerarRel(t, x.admin, "/v1/relatorios/estoque-parado?dias_parado=1").Total; n != 7 {
		t.Errorf("1 dia (arroz vendido ontem, 1 dia sem vender): %d", n)
	}
	expect(t, x.admin.do("GET", "/v1/relatorios/estoque-parado?dias_parado=0", nil), 422)
	expect(t, x.admin.do("GET", "/v1/relatorios/estoque-parado?dias_parado=abc", nil), 422)

	// ordenação padrão por dias, do maior para o menor: o sem venda e sem entrada (Kit, 5 × 12) vem primeiro
	g = gerarRel(t, x.admin, "/v1/relatorios/estoque-parado?colunas=produto,valor&per_page=2&page=1")
	if g.Total != 5 || len(g.linhas()) != 2 || g.linhas()[0][0] != "Kit festa" || g.linhas()[0][1] != "60.00" || g.linhas()[1][0] != "Antigo 181" {
		t.Errorf("ordem e página: %v", g.linhas())
	}

	// sem custos, sem custo; loja de outra empresa e de outro usuário recusadas
	perms := []string{"relatorios.estoque.ver", "itens.produtos.ver", "vendas.vendas.ver"}
	u := usuarioComLojas(t, h, x.admin, "EST07P Sem Custo", perms, []string{v.b.loja})
	g = gerarRel(t, u, "/v1/relatorios/estoque-parado")
	if g.Total != 5 || cartao(g, "Valor imobilizado") != nil {
		t.Fatalf("sem custos: %+v", g.Cartoes)
	}
	expect(t, u.do("GET", "/v1/relatorios/estoque-parado?colunas=produto,valor", nil), 422)
	expect(t, usuarioComLojas(t, h, x.admin, "EST07P Sem Vendas", []string{"relatorios.estoque.ver", "itens.produtos.ver"}, []string{v.b.loja}).do("GET", "/v1/relatorios/estoque-parado", nil), 403)
	o, _ := h.empresa("EST07P Outra")
	if n := gerarRel(t, o, "/v1/relatorios/estoque-parado").Total; n != 0 {
		t.Errorf("outra empresa vê %d linhas", n)
	}
	var lojasO []map[string]any
	o.do("GET", "/v1/lojas", nil).JSON(&lojasO)
	// loja de outra empresa não existe para esta (RLS): o motor de relatórios responde 422 «Loja inexistente», como desde o R-01
	if r := x.admin.do("GET", "/v1/relatorios/estoque-parado?loja_id="+lojasO[0]["id"].(string), nil); r.Status != 422 || !strings.Contains(string(r.Body), "Loja inexistente") {
		t.Errorf("loja de outra empresa: %d %s", r.Status, r.Body)
	}

	// exportação: o mesmo motor
	rx := x.admin.do("GET", "/v1/relatorios/estoque-parado/exportar?formato=csv&colunas=produto,valor", nil)
	expect(t, rx, 200)
	if csv := string(rx.Body); !strings.Contains(csv, "Kit festa") || strings.Contains(csv, "Arroz 5 kg") {
		t.Errorf("csv: %s", csv)
	}

	// MCP: o mesmo service, pelo gerar_relatorio
	s := h.sessaoMCP(t, x.admin)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "estoque-parado", "filtros": map[string]string{"dias_parado": "91"}}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"total":4`) {
		t.Errorf("mcp: %v %v", err, textoMCP(res))
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "idade-estoque", "colunas": []string{"produto", "faixa"}}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"total":7`) || !strings.Contains(textoMCP(res), "Sem entrada") {
		t.Errorf("mcp idade: %v %v", err, textoMCP(res))
	}
}
