package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// R-05: Estoque (posição), Movimentações de estoque e Cotações.

func TestRelatoriosEstoquePosicao(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R05")
	c := x.admin
	b := carregarBase(t, c)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Arroz: custo final 12 (10 + 2); A tem 8 (mínimo 5) e B tem 4. Feijão: custo 5; A tem 2 (mínimo 2) e depois sai 5 (fica −3).
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz 5 kg", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "5", "maximo": "100", "atual": "8"}}}))
	expect(t, r, 201)
	arroz := r.M()["id"].(string)
	expect(t, x.adminB.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": arroz, "quantidade": "4"}}}), 201) // a loja B passa a ter 4
	r = c.do("POST", "/v1/produtos", produto(b, "Feijão 1 kg", map[string]any{"custo": "5,00", "despesas_acessorias": "0", "lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "2", "maximo": "0", "atual": "2"}}}))
	expect(t, r, 201)
	feijao := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": feijao, "quantidade": "5"}}}), 201)
	// um produto sem saldo e inativo
	r = c.do("POST", "/v1/produtos", produto(b, "Sabão inativo", map[string]any{"ativo": false, "lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "0"}}}))
	expect(t, r, 201)
	var atacado string
	exec(`INSERT INTO tabelas_preco(id,tenant_id,nome,lucro_pct,forma_utilizacao,padrao,ativo) SELECT gen_random_uuid(),tenant_id,'Atacado',10,'ilimitada',false,true FROM tabelas_preco WHERE id=$1`, b.tabela)
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tabelas_preco WHERE nome='Atacado' AND tenant_id=(SELECT tenant_id FROM tabelas_preco WHERE id=$1)`, b.tabela).Scan(&atacado); err != nil {
		t.Fatal(err)
	}
	preco := func(item, tabela, valor string) {
		exec(`INSERT INTO item_precos(tenant_id,item_id,tabela_id,lucro_pct,valor) SELECT tenant_id,$1,$2,0,$3::numeric FROM itens WHERE id=$1
 ON CONFLICT (item_id,tabela_id) DO UPDATE SET valor=EXCLUDED.valor`, item, tabela, valor)
	}
	preco(arroz, b.tabela, "15.60")
	preco(feijao, b.tabela, "7.00")
	preco(arroz, atacado, "13.00")
	preco(feijao, atacado, "6.00")
	colPrecoVarejo, colPrecoAtacado := "preco_"+strings.ReplaceAll(b.tabela, "-", ""), "preco_"+strings.ReplaceAll(atacado, "-", "")

	// Catálogo: as três saídas de estoque, com uma coluna por tabela de preço marcada por padrão.
	var cat []struct {
		ID      string `json:"id"`
		Grupo   string `json:"grupo"`
		Colunas []struct {
			ID     string `json:"id"`
			Titulo string `json:"titulo"`
			Padrao bool   `json:"padrao"`
		} `json:"colunas"`
	}
	c.do("GET", "/v1/relatorios", nil).JSON(&cat)
	achou := map[string]bool{}
	for _, d := range cat {
		if d.Grupo != "estoque" {
			continue
		}
		achou[d.ID] = true
		if d.ID == "estoque" {
			precos := 0
			for _, col := range d.Colunas {
				if strings.HasPrefix(col.ID, "preco_") && col.Padrao && (col.Titulo == "Varejo" || col.Titulo == "Atacado") {
					precos++
				}
			}
			if precos != 2 {
				t.Errorf("colunas de preço do catálogo: %+v", d.Colunas)
			}
		}
	}
	if !achou["estoque"] || !achou["movimentacoes-estoque"] || !achou["cotacoes"] {
		t.Fatalf("catálogo de estoque: %v", achou)
	}

	colunas := "&colunas=codigo,nome,unidade,estoque,minimo,maximo,diferenca,custo_unit,custo_total," + colPrecoVarejo + "," + colPrecoAtacado
	// Loja A: arroz 8 (custo 12, total 96) e feijão −3 (custo 5, total −15); ordem alfabética.
	g := gerarRel(t, c, "/v1/relatorios/estoque?loja_id="+x.lojaA+colunas)
	m := g.mapas()
	if g.Total != 3 || len(m) != 3 || !strings.HasPrefix(m[0]["nome"], "Arroz") || !strings.HasPrefix(m[1]["nome"], "Feijão") {
		t.Fatalf("posição da loja A: %+v", m)
	}
	if a := m[0]; a["estoque"] != "8" || a["minimo"] != "5" || a["maximo"] != "100" || a["diferenca"] != "3" || a["custo_unit"] != "12.00" || a["custo_total"] != "96.00" || a["unidade"] != "UN" ||
		a[colPrecoVarejo] != "15.60" || a[colPrecoAtacado] != "13.00" {
		t.Fatalf("arroz: %+v", a)
	}
	// saldo negativo aparece com sinal e abate o custo total
	if f := m[1]; f["estoque"] != "-3" || f["diferenca"] != "-5" || f["custo_total"] != "-15.00" || f[colPrecoVarejo] != "7.00" {
		t.Fatalf("feijão: %+v", f)
	}
	// cartões: 8 − 3 unidades; custo 96 − 15; Varejo 8×15,60 − 3×7 = 103,80; Atacado 8×13 − 3×6 = 86
	if valorCartao(t, g, "Quantidade") != "5" || valorCartao(t, g, "Custo total") != "81.00" || valorCartao(t, g, "Total Varejo") != "103.80" || valorCartao(t, g, "Total Atacado") != "86.00" {
		t.Fatalf("cartões: %+v", g.Cartoes)
	}
	// «todas»: arroz soma as duas lojas (12); o feijão só existe na A
	g = gerarRel(t, c, "/v1/relatorios/estoque?loja_id=todas&colunas=nome,estoque,custo_total")
	m = g.mapas()
	if m[0]["estoque"] != "12" || m[0]["custo_total"] != "144.00" || valorCartao(t, g, "Quantidade") != "9" || valorCartao(t, g, "Custo total") != "129.00" {
		t.Fatalf("todas as lojas: %+v %+v", m, g.Cartoes)
	}
	// filtros: situação, ativo, nome, código; ordenação
	if g = gerarRel(t, c, "/v1/relatorios/estoque?loja_id="+x.lojaA+"&situacao_estoque=negativo"); g.Total != 1 || !strings.HasPrefix(g.mapas()[0]["nome"], "Feijão") {
		t.Errorf("negativo: %+v", g.linhas())
	}
	if g = gerarRel(t, c, "/v1/relatorios/estoque?loja_id="+x.lojaA+"&situacao_estoque=abaixo_minimo"); g.Total != 1 || !strings.HasPrefix(g.mapas()[0]["nome"], "Feijão") {
		t.Errorf("abaixo do mínimo: %+v", g.linhas())
	}
	if n := gerarRel(t, c, "/v1/relatorios/estoque?ativo=nao&colunas=nome").Total; n != 1 {
		t.Errorf("inativos: %d", n)
	}
	if n := gerarRel(t, c, "/v1/relatorios/estoque?nome=arroz").Total; n != 1 {
		t.Errorf("nome: %d", n)
	}
	var cod string
	if err := h.db.Sys.QueryRow(ctx, `SELECT codigo FROM itens WHERE id=$1`, feijao).Scan(&cod); err != nil {
		t.Fatal(err)
	}
	if g = gerarRel(t, c, "/v1/relatorios/estoque?codigo="+cod); g.Total != 1 {
		t.Errorf("código: %d", g.Total)
	}
	g = gerarRel(t, c, "/v1/relatorios/estoque?loja_id="+x.lojaA+"&sort=estoque&order=desc&colunas=nome,estoque")
	if m = g.mapas(); m[0]["estoque"] != "8" || m[2]["estoque"] != "-3" {
		t.Errorf("ordem por estoque: %+v", m)
	}
	// sem seletor de período; filtros de outra empresa e valores inválidos
	expect(t, c.do("GET", "/v1/relatorios/estoque?de=2026-01-01", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/estoque?situacao_estoque=nada", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/estoque?grupo_id=00000000-0000-0000-0000-000000000001", nil), 422)
	// exportação com as mesmas colunas
	rx := c.do("GET", "/v1/relatorios/estoque/exportar?formato=csv&loja_id="+x.lojaA+"&colunas=nome,estoque,custo_total", nil)
	expect(t, rx, 200)
	if csv := string(rx.Body); !strings.Contains(csv, "Arroz 5 kg") || !strings.Contains(csv, "-15.00") {
		t.Errorf("csv: %s", csv)
	}

	// Quem não tem relatorios.custos.ver não recebe custo (colunas e cartão), nem pedindo; e só enxerga a loja A.
	u := usuarioComLojas(t, h, c, "R05 Sem Custo", []string{"relatorios.estoque.ver", "itens.produtos.ver", "estoque.movimentacoes.ver", "estoque.cotacoes.ver"}, []string{x.lojaA})
	g = gerarRel(t, u, "/v1/relatorios/estoque")
	if g.Total != 3 || cartao(g, "Custo total") != nil || valorCartao(t, g, "Quantidade") != "5" || valorCartao(t, g, "Total Varejo") != "103.80" {
		t.Fatalf("sem custos: %+v", g.Cartoes)
	}
	for _, col := range g.Blocos[0].Colunas {
		if col.ID == "custo_unit" || col.ID == "custo_total" {
			t.Errorf("coluna de custo vazou: %s", col.ID)
		}
	}
	expect(t, u.do("GET", "/v1/relatorios/estoque?colunas=nome,custo_total", nil), 422)
	expect(t, u.do("GET", "/v1/relatorios/estoque?sort=custo_total", nil), 422)
	ehProblema403(t, u.do("GET", "/v1/relatorios/estoque?loja_id="+x.lojaB, nil), "posição da loja B")
	// «todas» devolve só as lojas do usuário: arroz 8, não 12
	if m = gerarRel(t, u, "/v1/relatorios/estoque?loja_id=todas&colunas=nome,estoque").mapas(); m[0]["estoque"] != "8" {
		t.Errorf("restrição de lojas: %+v", m)
	}
	// permissões: sem o dado de origem ou sem a do relatório, 403
	sem := usuarioComLojas(t, h, c, "R05 So Produtos", []string{"itens.produtos.ver"}, []string{x.lojaA})
	expect(t, sem.do("GET", "/v1/relatorios/estoque", nil), 403)

	// Outra empresa não enxerga nada disto.
	o, _ := h.empresa("R05 Outra")
	for _, id := range []string{"estoque", "movimentacoes-estoque", "cotacoes"} {
		q := ""
		if id != "estoque" {
			q = "?de=2000-01-01&ate=2100-01-01"
		}
		if n := gerarRel(t, o, "/v1/relatorios/"+id+q).Total; n != 0 {
			t.Errorf("%s da outra empresa: %d", id, n)
		}
	}
	expect(t, o.do("GET", "/v1/relatorios/estoque?fornecedor_id="+arroz, nil), 422)

	// MCP: o mesmo service, pelo gerar_relatorio.
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "estoque", "filtros": map[string]string{"loja_id": x.lojaA}}})
	if err != nil || res.IsError {
		t.Fatalf("gerar_relatorio estoque: %v %v", err, textoMCP(res))
	}
	var viaMCP relResp
	if err := json.Unmarshal([]byte(textoMCP(res)), &viaMCP); err != nil {
		t.Fatal(err)
	}
	if viaMCP.Total != 3 || valorCartao(t, viaMCP, "Quantidade") != "5" {
		t.Errorf("estoque pelo MCP: %v", textoMCP(res))
	}
}

// Sem loja_id, o usuário de uma loja só vê a loja dele, como com o loja_id explícito: o produto que só existe na B não entra.
func TestRelatoriosEstoqueLojaPadrao(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R05L")
	c := x.admin
	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Arroz 5 kg", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "8"}}})), 201)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Azeite só na B", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaB, "minimo": "0", "maximo": "0", "atual": "3"}}})), 201)
	u := usuarioComLojas(t, h, c, "R05L Loja A", []string{"relatorios.estoque.ver", "itens.produtos.ver"}, []string{x.lojaA})
	comLoja := gerarRel(t, u, "/v1/relatorios/estoque?loja_id="+x.lojaA+"&colunas=nome").Total
	semLoja := gerarRel(t, u, "/v1/relatorios/estoque?colunas=nome").Total
	todas := gerarRel(t, u, "/v1/relatorios/estoque?loja_id=todas&colunas=nome").Total
	if comLoja != 1 || semLoja != comLoja || todas != comLoja {
		t.Errorf("contagem por loja: com loja_id=%d, sem loja_id=%d, todas=%d", comLoja, semLoja, todas)
	}
}

// Custo médio: uma entrada a custo 0 (ajuste, transferência ou migração) não puxa a média para baixo.
func TestRelatoriosMovimentacoesCustoZeroNaoPesa(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R05Z")
	c := x.admin
	b := carregarBase(t, c)
	ctx := context.Background()
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz 5 kg", map[string]any{"custo": "10,00", "despesas_acessorias": "0", "lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "8"}}}))
	expect(t, r, 201)
	arroz := r.M()["id"].(string)
	ultimaEntradaAjuste := func(custo string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `UPDATE estoque_movimentos SET custo_unit=$3::numeric WHERE id=(SELECT id FROM estoque_movimentos
 WHERE item_id=$1 AND loja_id=$2 AND origem='ajuste' AND tipo='entrada' ORDER BY created_at DESC LIMIT 1)`, arroz, x.lojaA, custo); err != nil {
			t.Fatal(err)
		}
	}
	custoMedio := func() string {
		t.Helper()
		for _, l := range gerarRel(t, c, "/v1/relatorios/movimentacoes-estoque?loja_id="+x.lojaA+"&colunas=nome,custo_medio").mapas() {
			if strings.HasPrefix(l["nome"], "Arroz") {
				return l["custo_medio"]
			}
		}
		t.Fatal("sem Arroz no relatório")
		return ""
	}
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": arroz, "quantidade": "5"}}}), 201)
	ultimaEntradaAjuste("14")
	antes := custoMedio()
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": arroz, "quantidade": "4"}}}), 201)
	ultimaEntradaAjuste("0")
	if depois := custoMedio(); antes == "" || depois != antes {
		t.Errorf("entrada a custo 0 mudou o custo médio: antes %q, depois %q", antes, depois)
	}
}

func TestRelatoriosMovimentacoesEstoque(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R05M")
	c := x.admin
	b := carregarBase(t, c)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	r := c.do("POST", "/v1/produtos", produto(b, "Arroz 5 kg", map[string]any{"ncm": "1006.30.21", "lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "8"}}}))
	expect(t, r, 201)
	arroz := r.M()["id"].(string)
	expect(t, x.adminB.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": arroz, "quantidade": "4"}}}), 201)
	r = c.do("POST", "/v1/produtos", produto(b, "Feijão 1 kg", map[string]any{"custo": "5,00", "despesas_acessorias": "0", "lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "2"}}}))
	expect(t, r, 201)
	feijao := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Sem movimento", map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "0"}}})), 201)
	// Loja A: arroz entra 5 (custo 14) e sai 3; feijão sai 5. Depois as datas são fixadas à mão.
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": arroz, "quantidade": "5"}}}), 201)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": arroz, "quantidade": "3"}}}), 201)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": feijao, "quantidade": "5"}}}), 201)
	dia := func(item, loja, origem, tipo, quando, custo string) {
		exec(`UPDATE estoque_movimentos SET created_at=$5::timestamptz, custo_unit=$6::numeric WHERE item_id=$1 AND loja_id=$2 AND origem=$3 AND tipo=$4`, item, loja, origem, tipo, quando, custo)
	}
	origemInicial := func(item, loja string) string {
		var o string
		if err := h.db.Sys.QueryRow(ctx, `SELECT origem FROM estoque_movimentos WHERE item_id=$1 AND loja_id=$2 AND origem<>'ajuste' LIMIT 1`, item, loja).Scan(&o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	dia(arroz, x.lojaA, origemInicial(arroz, x.lojaA), "entrada", "2026-10-10 12:00:00-03", "12")
	dia(arroz, x.lojaB, "ajuste", "entrada", "2026-10-10 12:00:00-03", "12")
	dia(arroz, x.lojaA, "ajuste", "entrada", "2026-11-05 12:00:00-03", "14")
	dia(arroz, x.lojaA, "ajuste", "saida", "2026-11-20 12:00:00-03", "12")
	dia(feijao, x.lojaA, origemInicial(feijao, x.lojaA), "entrada", "2026-10-12 12:00:00-03", "5")
	dia(feijao, x.lojaA, "ajuste", "saida", "2026-11-06 12:00:00-03", "5")

	base := "/v1/relatorios/movimentacoes-estoque?loja_id=" + x.lojaA
	linha := func(g relResp, nome string) map[string]string {
		for _, l := range g.mapas() {
			if strings.HasPrefix(l["nome"], nome) {
				return l
			}
		}
		t.Fatalf("sem %s: %+v", nome, g.mapas())
		return nil
	}
	// Novembro: arroz 8 + 5 − 3 = 10 (custo médio das entradas do período: 14); feijão 2 − 5 = −3. «Sem movimento» não entra.
	g := gerarRel(t, c, base+"&de=2026-11-01&ate=2026-11-30")
	if g.Total != 2 || len(g.Cartoes) != 0 {
		t.Fatalf("novembro: %+v", g)
	}
	if a := linha(g, "Arroz"); a["anterior"] != "8" || a["entrada"] != "5" || a["saida"] != "3" || a["saldo"] != "10" || a["custo_medio"] != "14.00" || a["ncm"] != "10063021" && a["ncm"] != "1006.30.21" || a["unidade"] != "UN" || a["barras"] == "" {
		t.Fatalf("arroz de novembro: %+v", a)
	}
	if f := linha(g, "Feijão"); f["anterior"] != "2" || f["entrada"] != "0" || f["saida"] != "5" || f["saldo"] != "-3" || f["barras"] != "SEM GTIN" && f["barras"] == "" {
		t.Fatalf("feijão de novembro: %+v", f)
	}
	// Todo o período (padrão): anterior 0; arroz entra 13 e sai 3; custo médio (8×12 + 5×14) ÷ 13 = 12,77.
	g = gerarRel(t, c, base)
	if a := linha(g, "Arroz"); a["anterior"] != "0" || a["entrada"] != "13" || a["saida"] != "3" || a["saldo"] != "10" || a["custo_medio"] != "12.77" {
		t.Fatalf("arroz de todo o período: %+v", a)
	}
	// Meio do mês: o que veio antes entra no estoque anterior (8 + 5 = 13); sem entrada.
	g = gerarRel(t, c, base+"&de=2026-11-10&ate=2026-11-30")
	if a := linha(g, "Arroz"); a["anterior"] != "13" || a["entrada"] != "0" || a["saida"] != "3" || a["saldo"] != "10" {
		t.Fatalf("arroz do meio do mês: %+v", a)
	}
	// Outubro: só as entradas iniciais, sem saída.
	g = gerarRel(t, c, base+"&de=2026-10-01&ate=2026-10-31")
	if a := linha(g, "Arroz"); a["anterior"] != "0" || a["entrada"] != "8" || a["saldo"] != "8" || a["custo_medio"] != "12.00" {
		t.Fatalf("arroz de outubro: %+v", a)
	}
	// O saldo do relatório fecha com o saldo real da loja (movimento.Aplicar): arroz 10, feijão −3.
	var atual string
	if err := h.db.Sys.QueryRow(ctx, `SELECT app_casas(atual,3)::text FROM item_lojas WHERE item_id=$1 AND loja_id=$2`, arroz, x.lojaA).Scan(&atual); err != nil || !strings.HasPrefix(atual, "10") {
		t.Fatalf("saldo real: %s %v", atual, err)
	}
	// «todas»: arroz soma a loja B (4 de entrada em outubro): entradas 17, saldo 14.
	g = gerarRel(t, c, "/v1/relatorios/movimentacoes-estoque?loja_id=todas")
	if a := linha(g, "Arroz"); a["entrada"] != "17" || a["saldo"] != "14" {
		t.Fatalf("todas as lojas: %+v", a)
	}
	// Filtros: nome, situação em estoque (negativo), ordenação e colunas.
	if n := gerarRel(t, c, base+"&nome=feij").Total; n != 1 {
		t.Errorf("nome: %d", n)
	}
	if g = gerarRel(t, c, base+"&situacao_estoque=negativo"); g.Total != 1 || !strings.HasPrefix(g.mapas()[0]["nome"], "Feijão") {
		t.Errorf("negativo: %+v", g.linhas())
	}
	if m := gerarRel(t, c, base+"&sort=saldo&order=desc&colunas=nome,saldo").mapas(); m[0]["saldo"] != "10" {
		t.Errorf("ordem: %+v", m)
	}
	expect(t, c.do("GET", base+"&de=2026-12-01&ate=2026-11-01", nil), 422)
	expect(t, c.do("GET", base+"&ativo=sim", nil), 422)

	// Custo médio só com relatorios.custos.ver; o usuário da loja A não vê a B.
	u := usuarioComLojas(t, h, c, "R05M Sem Custo", []string{"relatorios.estoque.ver", "estoque.movimentacoes.ver", "itens.produtos.ver"}, []string{x.lojaA})
	g = gerarRel(t, u, "/v1/relatorios/movimentacoes-estoque")
	for _, col := range g.Blocos[0].Colunas {
		if col.ID == "custo_medio" {
			t.Errorf("custo médio vazou")
		}
	}
	if a := linha(g, "Arroz"); a["entrada"] != "13" || a["saldo"] != "10" {
		t.Errorf("restrição de lojas: %+v", a)
	}
	expect(t, u.do("GET", "/v1/relatorios/movimentacoes-estoque?colunas=nome,custo_medio", nil), 422)
	ehProblema403(t, u.do("GET", "/v1/relatorios/movimentacoes-estoque?loja_id="+x.lojaB, nil), "movimentações da loja B")
	// exportar
	rx := c.do("GET", "/v1/relatorios/movimentacoes-estoque/exportar?formato=xlsx&loja_id="+x.lojaA, nil)
	expect(t, rx, 200)
}

func TestRelatoriosCotacoes(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R05C")
	c := x.admin
	b := carregarBase(t, c)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	f1 := fornecedor(t, c, "04221987000125", "Espumil")
	f2 := fornecedor(t, c, "11222333000181", "Arco Verde")
	var ids []string
	for _, n := range []string{"Lava-louças", "Amaciante"} {
		r := c.do("POST", "/v1/produtos", produto(b, n, map[string]any{"lojas": []map[string]any{{"loja_id": x.lojaA, "minimo": "0", "maximo": "0", "atual": "1"}, {"loja_id": x.lojaB, "minimo": "0", "maximo": "0", "atual": "1"}}}))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	cot := func(cl *client, data string, forn []string, itens ...string) string {
		t.Helper()
		var fs, is []map[string]any
		for _, f := range forn {
			fs = append(fs, map[string]any{"fornecedor_id": f, "email": "cotacao@fornecedor.test"})
		}
		for _, i := range itens {
			is = append(is, map[string]any{"item_id": i, "quantidade": "10"})
		}
		r := cl.do("POST", "/v1/cotacoes", map[string]any{"data": data, "prazo": "2026-12-20", "fornecedores": fs, "itens": is})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	c1 := cot(c, "2026-11-05", []string{f1, f2}, ids[0], ids[1]) // rascunho
	c2 := cot(c, "2026-11-08", []string{f1}, ids[0])             // aguardando
	c3 := cot(c, "2026-11-12", []string{f2}, ids[1])             // respondida
	cot(c, "2026-10-15", []string{f1}, ids[0])                   // fora do período
	cot(x.adminB, "2026-11-09", []string{f1}, ids[0])            // da loja B
	_ = c1
	exec(`UPDATE cotacoes SET enviada_em=now() WHERE id=$1`, c2)
	exec(`UPDATE cotacoes SET enviada_em=now() WHERE id=$1`, c3)
	exec(`UPDATE cotacao_fornecedores SET respondido_em=now() WHERE cotacao_id=$1`, c3)

	base := "/v1/relatorios/cotacoes?loja_id=" + x.lojaA + "&de=2026-11-01&ate=2026-11-30"
	g := gerarRel(t, c, base)
	m := g.mapas()
	// ordem padrão: data, da mais nova para a mais antiga
	if g.Total != 3 || len(m) != 3 || m[0]["numero"] != "3" || m[1]["numero"] != "2" || m[2]["numero"] != "1" {
		t.Fatalf("cotações de novembro: %+v", m)
	}
	if m[0]["situacao"] != "Respondida" || m[0]["respostas"] != "1 de 1" || m[0]["fornecedores"] != "Arco Verde" || m[0]["itens"] != "1" || m[0]["data"] != "2026-11-12" {
		t.Errorf("cotação 3: %+v", m[0])
	}
	if m[1]["situacao"] != "Aguardando resposta" || m[1]["respostas"] != "0 de 1" || m[2]["situacao"] != "Rascunho" || m[2]["fornecedores"] != "Arco Verde, Espumil" || m[2]["respostas"] != "0 de 2" || m[2]["itens"] != "2" || m[2]["prazo"] != "2026-12-20" {
		t.Errorf("cotações 1 e 2: %+v", m)
	}
	if valorCartao(t, g, "Cotações") != "3" || valorCartao(t, g, "Aguardando resposta") != "1" || valorCartao(t, g, "Respondidas") != "1" || valorCartao(t, g, "Compra gerada") != "0" {
		t.Errorf("cartões: %+v", g.Cartoes)
	}
	if d := cartao(g, "Cotações")["detalhe"].(string); d != "no período · 1 em rascunho" {
		t.Errorf("detalhe: %q", d)
	}
	// filtros
	if g = gerarRel(t, c, base+"&fornecedor_id="+f1); g.Total != 2 {
		t.Errorf("fornecedor: %d", g.Total)
	}
	if g = gerarRel(t, c, base+"&item_id="+ids[1]); g.Total != 2 {
		t.Errorf("produto: %d", g.Total)
	}
	if g = gerarRel(t, c, base+"&numero=2"); g.Total != 1 || g.mapas()[0]["situacao"] != "Aguardando resposta" {
		t.Errorf("número: %+v", g.linhas())
	}
	if g = gerarRel(t, c, base+"&situacao=respondida"); g.Total != 1 || valorCartao(t, g, "Cotações") != "1" {
		t.Errorf("situação: %+v", g.Cartoes)
	}
	if g = gerarRel(t, c, base+"&sort=numero&order=asc"); g.mapas()[0]["numero"] != "1" {
		t.Errorf("ordem: %+v", g.linhas())
	}
	if n := gerarRel(t, c, "/v1/relatorios/cotacoes?loja_id="+x.lojaA+"&de=2000-01-01&ate=2100-01-01").Total; n != 4 {
		t.Errorf("todo o período da loja A: %d", n)
	}
	expect(t, c.do("GET", base+"&numero=abc", nil), 422)
	expect(t, c.do("GET", base+"&numero=12abc", nil), 422)
	expect(t, c.do("GET", base+"&situacao=nada", nil), 422)
	expect(t, c.do("GET", base+"&item_id="+f1, nil), 422)
	// lojas: «todas» para o administrador soma as duas; o usuário só da A não vê a B
	if n := gerarRel(t, c, "/v1/relatorios/cotacoes?loja_id=todas&de=2000-01-01&ate=2100-01-01").Total; n != 5 {
		t.Errorf("todas para o administrador: %d", n)
	}
	u := usuarioComLojas(t, h, c, "R05C So A", []string{"relatorios.estoque.ver", "estoque.cotacoes.ver"}, []string{x.lojaA})
	if n := gerarRel(t, u, "/v1/relatorios/cotacoes?loja_id=todas&de=2000-01-01&ate=2100-01-01").Total; n != 4 {
		t.Errorf("usuário da loja A: %d", n)
	}
	ehProblema403(t, u.do("GET", "/v1/relatorios/cotacoes?loja_id="+x.lojaB, nil), "cotações da loja B")
	expect(t, usuarioComLojas(t, h, c, "R05C Sem Relatorio", []string{"estoque.cotacoes.ver"}, []string{x.lojaA}).do("GET", "/v1/relatorios/cotacoes", nil), 403)
	// exportar
	rx := c.do("GET", "/v1/relatorios/cotacoes/exportar?formato=csv&loja_id="+x.lojaA+"&de=2026-11-01&ate=2026-11-30", nil)
	expect(t, rx, 200)
	if csv := string(rx.Body); !strings.Contains(csv, "Arco Verde, Espumil") || !strings.Contains(csv, "Respondida") {
		t.Errorf("csv: %s", csv)
	}
}
