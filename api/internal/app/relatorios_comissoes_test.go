package app_test

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/platform/br"
	"reflect"
	"testing"
)

func TestRelatorioComissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Relatérios comissões")
	f := montarComissoes(t, h, c)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET comissao_pct=20 WHERE id=$1`, f.arroz); err != nil {
		t.Fatal(err)
	}
	casos := []struct{ id, valor string }{{"comissoes-produtos", "9.36"}, {"comissoes-servicos", "10.00"}, {"comissao-financeira", "19.36"}}
	// a chave mcp:read vê só a comissão do funcionário de quem a criou (SEG-17/SEG-20: vendas.comissoes.todos fica fora do escopo);
	// por isso a paridade HTTP x MCP é conferida com a vendedora Ana dos dois lados, e os totais da empresa pelo HTTP do admin
	grupoGanha(t, c, "Vendedor", "config.chaves_api", "relatorios.vendas.ver", "relatorios.financeiro.ver")
	sess := h.sessaoMCPNome(t, f.anaC, "Relatérios comissões", "mcp:read")
	for _, tc := range casos {
		path := "/v1/relatorios/" + tc.id + "?de=2020-03-01&ate=2020-03-31"
		rel := gerarRel(t, c, path)
		if rel.Cartoes[1]["valor"] != tc.valor {
			t.Fatalf("%s: %v", tc.id, rel.Cartoes)
		}
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": tc.id, "filtros": map[string]string{"de": "2020-03-01", "ate": "2020-03-31"}}})
		if err != nil || res.IsError {
			t.Fatalf("MCP: %v %v", err, res)
		}
		var viaMCP relResp
		if err := json.Unmarshal([]byte(textoMCP(res)), &viaMCP); err != nil {
			t.Fatal(err)
		}
		if daAna := gerarRel(t, f.anaC, path); !reflect.DeepEqual(daAna, viaMCP) {
			t.Fatalf("HTTP e MCP divergem: %+v / %+v", daAna, viaMCP)
		}
		if len(viaMCP.Blocos) > 0 && len(viaMCP.Blocos[0].Linhas) == 0 && tc.id == "comissoes-produtos" {
			t.Fatalf("a chave da Ana devia ver a comissão dela: %+v", viaMCP)
		}
	}
	pendentes := gerarRel(t, c, "/v1/relatorios/comissao-financeira?de=2020-03-01&ate=2020-03-31&vendedor_id="+f.bruno)
	// Servico: 250 x 10% - 10 liberados = 15; produto sem baixa: 15,60 x 20% = 3,12.
	if pendentes.Cartoes[2]["valor"] != "18.12" {
		t.Fatalf("pendente: %v", pendentes.Cartoes)
	}
	// Arroz: 46,80 x 20% = 9,36; serviço: 100 recebidos x 10% = 10.
	for _, tc := range []struct{ filtro, valor string }{
		{"considerar_frete=sim", "12.91"}, {"considerar_frete=nao", "9.36"}, {"item_id=" + f.arroz, "9.36"}, {"cliente_id=" + f.cliente, "9.36"},
		{"vendedor_id=" + f.ana, "9.36"}, {"situacao_id=" + f.sitVen["Concretizada"], "9.36"},
		{"situacao_id=" + f.sitVen["Cancelada"], "0.00"}, {"tipo=servico", "0.00"},
		{"entrega_de=2030-01-01", "0.00"}, {"entrega_ate=2000-01-01", "0.00"},
	} {
		r := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?de=2020-03-01&ate=2020-03-31&"+tc.filtro)
		if r.Cartoes[1]["valor"] != tc.valor {
			t.Fatalf("%s: %v", tc.filtro, r.Cartoes)
		}
	}
	for _, campo := range []string{"cliente_id", "vendedor_id", "item_id", "grupo_id", "canal_id", "centro_custo_id", "situacao_id"} {
		expect(t, c.do("GET", "/v1/relatorios/comissoes-produtos?"+campo+"=invalido", nil), 422)
		expect(t, c.do("GET", "/v1/relatorios/comissoes-produtos?"+campo+"=00000000-0000-0000-0000-000000000001", nil), 422)
	}
	for _, tc := range []struct{ filtro, valor string }{
		{"regra_liberacao=integral", "9.36"}, {"regra_liberacao=parcial", "10.00"},
		{"situacao_comissao=pendente", "0.00"}, {"situacao_comissao=liberada", "19.36"},
		{"movimentacao=pagamentos", "0.00"}, {"movimentacao=recebimentos", "19.36"},
		{"valor_de=9999", "0.00"}, {"valor_ate=0", "0.00"},
		{"competencia_de=2030-01-01", "0.00"}, {"competencia_ate=2000-01-01", "0.00"},
	} {
		r := gerarRel(t, c, "/v1/relatorios/comissao-financeira?de=2020-03-01&ate=2020-03-31&"+tc.filtro)
		if r.Cartoes[1]["valor"] != tc.valor {
			t.Fatalf("%s: %v", tc.filtro, r.Cartoes)
		}
	}
	grupo := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Grupo comissão"})
	expect(t, grupo, 201)
	canal := c.do("POST", "/v1/canais-venda", map[string]any{"nome": "Canal comissão"})
	expect(t, canal, 201)
	centro := c.do("POST", "/v1/centros-custo", map[string]any{"nome": "Centro comissão"})
	expect(t, centro, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET grupo_id=$1 WHERE id=$2`, grupo.M()["id"], f.arroz); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET canal_id=$1,centro_custo_id=$2,prazo_entrega='2020-03-25' WHERE id=$3`, canal.M()["id"], centro.M()["id"], f.v2); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ filtro, valor string }{
		{"grupo_id=" + grupo.M()["id"].(string), "9.36"},
		{"canal_id=" + canal.M()["id"].(string), "6.24"},
		{"centro_custo_id=" + centro.M()["id"].(string), "6.24"},
		{"entrega_de=2020-03-25&entrega_ate=2020-03-25", "6.24"},
	} {
		r := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?de=2020-03-01&ate=2020-03-31&"+tc.filtro)
		if r.Cartoes[1]["valor"] != tc.valor {
			t.Fatalf("%s: %v", tc.filtro, r.Cartoes)
		}
	}
	servico := gerarRel(t, c, "/v1/relatorios/comissoes-servicos?de=2020-03-01&ate=2020-03-31&servico_id="+f.servico)
	if servico.Cartoes[1]["valor"] != "10.00" {
		t.Fatal(servico.Cartoes)
	}
	boleto := formasPorTipo(t, c)["boleto"]
	forma := gerarRel(t, c, "/v1/relatorios/comissao-financeira?de=2020-03-01&ate=2020-03-31&forma_id="+boleto)
	if forma.Cartoes[1]["valor"] != "10.00" {
		t.Fatal(forma.Cartoes)
	}
	for _, query := range []string{"valor_de=abc", "valor_de=20&valor_ate=10", "competencia_de=2020-04-01&competencia_ate=2020-03-01", "regra_liberacao=outra", "situacao_comissao=outra", "forma_id=invalido", "plano_conta_id=invalido"} {
		expect(t, c.do("GET", "/v1/relatorios/comissao-financeira?"+query, nil), 422)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET centro_custo_id=$1 WHERE origem='venda' AND origem_id=$2`, centro.M()["id"], f.v5); err != nil {
		t.Fatal(err)
	}
	financeiroCentro := gerarRel(t, c, "/v1/relatorios/comissao-financeira?de=2020-03-01&ate=2020-03-31&centro_custo_id="+centro.M()["id"].(string))
	if financeiroCentro.Cartoes[1]["valor"] != "10.00" {
		t.Fatal(financeiroCentro.Cartoes)
	}
	percentual := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?de=2020-03-01&ate=2020-03-31&comissao_percentual=sim&comissao_valor=nao")
	if percentual.Cartoes[1]["valor"] != "20.00%" {
		t.Fatal(percentual.Cartoes)
	}
	if cols := percentual.Blocos[0].Colunas; cols[len(cols)-1].ID != "percentual" {
		t.Fatal(cols)
	}
	percentualFrete := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?de=2020-03-01&ate=2020-03-31&comissao_percentual=sim&comissao_valor=nao&considerar_frete=sim")
	// A taxa aplicada continua 20%, mesmo com o arredondamento da comissão do frete.
	if percentualFrete.Cartoes[1]["valor"] != "20.00%" {
		t.Fatal(percentualFrete.Cartoes)
	}
	monetaria := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?de=2020-03-01&ate=2020-03-31&comissao_percentual=nao&comissao_valor=sim")
	if monetaria.Cartoes[1]["valor"] != "9.36" {
		t.Fatal(monetaria.Cartoes)
	}
	ambas := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?de=2020-03-01&ate=2020-03-31&comissao_percentual=sim&comissao_valor=sim")
	if ambas.Cartoes[1]["valor"] != "9.36" || ambas.Cartoes[2]["valor"] != "20.00%" {
		t.Fatal(ambas.Cartoes)
	}
	bruta := gerarRel(t, c, "/v1/relatorios/comissao-financeira?de=2020-03-01&ate=2020-03-31&exibir_comissao_bruta=sim")
	// 19,36 liberados + 18,12 ainda pendentes = 37,48 antes de devoluções.
	if bruta.Cartoes[2]["valor"] != "37.48" {
		t.Fatal(bruta.Cartoes)
	}
	expect(t, c.do("GET", "/v1/relatorios/comissoes-produtos?comissao_percentual=nao&comissao_valor=nao", nil), 422)
	plano := ""
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		if p["codigo"] == "2.1.1" {
			plano = p["id"].(string)
		}
	}
	if plano == "" {
		t.Fatal("Plano de receita ausente")
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET plano_conta_id=$1 WHERE origem='venda' AND origem_id=$2`, plano, f.v5); err != nil {
		t.Fatal(err)
	}
	categoria := gerarRel(t, c, "/v1/relatorios/comissao-financeira?de=2020-03-01&ate=2020-03-31&plano_conta_id="+plano+"&vendedor_id="+f.bruno)
	if categoria.Cartoes[1]["valor"] != "10.00" {
		t.Fatal(categoria.Cartoes)
	}
	confirmado := gerarRel(t, c, "/v1/relatorios/comissao-financeira?de=2020-03-01&ate=2020-03-31&situacao=confirmado&vendedor_id="+f.bruno)
	if confirmado.Cartoes[1]["valor"] != "10.00" {
		t.Fatal(confirmado.Cartoes)
	}
	atual := c.do("GET", "/v1/vendas/comissoes?de=2020-03-01&ate=2020-03-31", nil).M()
	if atual["total_comissao"] != "19.36" {
		t.Fatalf("V-06: %v", atual)
	}
	// A baixa de abril libera os 60% restantes da venda de serviço (R$ 15).
	abril := gerarRel(t, c, "/v1/relatorios/comissao-financeira?de=2020-04-01&ate=2020-04-30&vendedor_id="+f.bruno)
	if abril.Cartoes[1]["valor"] != "15.00" {
		t.Fatalf("baixa parcial: %v", abril.Cartoes)
	}
	outra, _ := h.empresa("Outra comissão")
	if rel := gerarRel(t, outra, "/v1/relatorios/comissao-financeira?de=2020-03-01&ate=2020-03-31"); rel.Total != 0 {
		t.Fatal("vazamento entre empresas")
	}
	restrito := usuarioComLojas(t, h, c, "Relatório restrito", []string{"relatorios.*", "vendas.comissoes.todos"}, []string{f.loja})
	expect(t, restrito.do("GET", "/v1/relatorios/comissao-financeira?loja_id="+lojaAtual(outra), nil), 422)
	filial := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial restrita", "cnpj": "11222333000181"})
	expect(t, filial, 201)
	expect(t, restrito.do("GET", "/v1/relatorios/comissao-financeira?loja_id="+filial.M()["id"].(string), nil), 403)
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v2, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	q := "?de=" + br.Hoje() + "&ate=" + br.Hoje() + "&vendedor_id=" + f.ana
	devolucao := gerarRel(t, c, "/v1/relatorios/comissoes-produtos"+q)
	atualDevolucao := c.do("GET", "/v1/vendas/comissoes"+q, nil).M()
	if devolucao.Cartoes[1]["valor"] != "-3.12" || devolucao.Cartoes[1]["valor"] != atualDevolucao["total_comissao"] {
		t.Fatalf("devolucao: %v / %v", devolucao.Cartoes, atualDevolucao)
	}

}

// Revisão da R-09: padrão do frete, pendência por período, agrupamento, devoluções, permissões e lojas.
func TestRelatorioComissoesRevisao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Relatórios comissões revisão")
	f := montarComissoes(t, h, c)
	v06 := func(q string) string {
		return c.do("GET", "/v1/vendas/comissoes?"+q, nil).M()["total_comissao"].(string)
	}
	periodo := "de=2020-03-01&ate=2020-03-31"

	// O padrão (sem considerar_frete) bate com a V-06; o frete é opt-in.
	padrao := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?"+periodo+"&vendedor_id="+f.ana)
	if padrao.Cartoes[1]["valor"] != v06(periodo+"&vendedor_id="+f.ana) {
		t.Fatalf("padrão diverge da V-06: %v", padrao.Cartoes)
	}
	comFrete := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?"+periodo+"&vendedor_id="+f.ana+"&considerar_frete=sim")
	if comFrete.Cartoes[1]["valor"] == padrao.Cartoes[1]["valor"] {
		t.Fatalf("frete não alterou o total: %v", comFrete.Cartoes)
	}

	// Pendente só do período: a venda sem baixa de março não aparece no relatório de abril.
	pend := func(q string) string {
		return gerarRel(t, c, "/v1/relatorios/comissao-financeira?"+q+"&vendedor_id="+f.bruno).Cartoes[2]["valor"].(string)
	}
	if got := pend(periodo); got != "16.56" {
		t.Fatalf("pendente de março: %s", got)
	}
	if got := pend("de=2020-04-01&ate=2020-04-30"); got != "0.00" {
		t.Fatalf("pendente de abril deveria excluir vendas de março: %s", got)
	}
	// Paridade com a V-06 no modo «ao receber».
	for _, p := range []string{periodo, "de=2020-04-01&ate=2020-04-30"} {
		r := gerarRel(t, c, "/v1/relatorios/comissao-financeira?"+p+"&vendedor_id="+f.bruno)
		if r.Cartoes[1]["valor"] != v06(p+"&vendedor_id="+f.bruno) {
			t.Fatalf("%s: %v / V-06 %s", p, r.Cartoes, v06(p+"&vendedor_id="+f.bruno))
		}
	}

	// Duas vendas do mesmo item e vendedor: a linha agrupada não herda data nem número da primeira.
	ag := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?"+periodo+"&vendedor_id="+f.ana+"&comissao_percentual=sim&comissao_valor=sim")
	if ag.Total != 1 {
		t.Fatalf("grupo: %v", ag.linhas())
	}
	idx := map[string]int{}
	for i, col := range ag.Blocos[0].Colunas {
		idx[col.ID] = i
	}
	l := ag.linhas()[0]
	if l[idx["data"]] != "" || l[idx["numero"]] != "" {
		t.Fatalf("data/número de grupo com várias vendas: %v", l)
	}
	if l[idx["percentual"]] != "3.50" || l[idx["regra"]] == "" {
		t.Fatalf("percentual/regra idênticos deveriam permanecer: %v", l)
	}

	// Exibição: percentual vazio conta como «não».
	expect(t, c.do("GET", "/v1/relatorios/comissoes-produtos?comissao_valor=nao", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/comissoes-servicos?comissao_percentual=nao&comissao_valor=nao", nil), 422)

	// Permissões: só a de comissões não abre os relatórios; sem comissões também não.
	soCom := usuarioComLojas(t, h, c, "So Comissoes", []string{"vendas.comissoes.ver"}, []string{f.loja})
	semCom := usuarioComLojas(t, h, c, "Sem Comissoes", []string{"relatorios.*"}, []string{f.loja})
	semRel := usuarioComLojas(t, h, c, "Sem Relatorios", []string{"vendas.comissoes.ver", "vendas.comissoes.todos"}, []string{f.loja})
	for _, u := range []*client{soCom, semCom, semRel} {
		for _, id := range []string{"comissoes-produtos", "comissoes-servicos", "comissao-financeira"} {
			expect(t, u.do("GET", "/v1/relatorios/"+id+"?"+periodo, nil), 403)
			expect(t, u.do("GET", "/v1/relatorios/"+id+"/exportar?formato=csv&"+periodo, nil), 403)
		}
	}
	proprio := usuarioComLojas(t, h, c, "Comissao Propria", []string{"relatorios.*", "vendas.comissoes.ver"}, []string{f.loja})
	// Só a comissão própria: abre o relatório, mas não enxerga as vendas dos outros vendedores.
	if r := gerarRel(t, proprio, "/v1/relatorios/comissoes-produtos?"+periodo); r.Total != 0 || r.Cartoes[1]["valor"] != "0.00" {
		t.Fatalf("comissão própria vazou vendas de outros: %v", r.Cartoes)
	}

	// Loja restrita: linhas, cartões e exportação só enxergam a loja do usuário.
	filial := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial comissão", "cnpj": "11222333000181"})
	expect(t, filial, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET loja_id=$1 WHERE id=$2`, filial.M()["id"], f.v2); err != nil {
		t.Fatal(err)
	}
	restrito := usuarioComLojas(t, h, c, "Comissao Restrita", []string{"relatorios.*", "vendas.comissoes.todos"}, []string{f.loja})
	for _, id := range []string{"comissoes-produtos", "comissao-financeira"} {
		base := "/v1/relatorios/" + id + "?" + periodo
		admin := gerarRel(t, c, base+"&loja_id=todas")
		daLoja := gerarRel(t, c, base+"&loja_id="+f.loja)
		visto := gerarRel(t, restrito, base+"&loja_id=todas")
		if !reflect.DeepEqual(visto.Cartoes, daLoja.Cartoes) || visto.Total != daLoja.Total || reflect.DeepEqual(visto.Cartoes, admin.Cartoes) {
			t.Fatalf("%s: restrito %v (%d) / loja %v (%d) / todas %v", id, visto.Cartoes, visto.Total, daLoja.Cartoes, daLoja.Total, admin.Cartoes)
		}
		csvR := restrito.do("GET", "/v1/relatorios/"+id+"/exportar?formato=csv&"+periodo+"&loja_id=todas", nil)
		csvL := c.do("GET", "/v1/relatorios/"+id+"/exportar?formato=csv&"+periodo+"&loja_id="+f.loja, nil)
		expect(t, csvR, 200)
		if string(csvR.Body) != string(csvL.Body) {
			t.Fatalf("%s: exportação do restrito difere da loja:\n%s\n%s", id, csvR.Body, csvL.Body)
		}
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET loja_id=$1 WHERE id=$2`, f.loja, f.v2); err != nil {
		t.Fatal(err)
	}

	// Devoluções: com frete o estorno leva o rateio; sem frete (padrão) segue a V-06.
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v1, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	hoje := "de=" + br.Hoje() + "&ate=" + br.Hoje() + "&vendedor_id=" + f.ana
	sem := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?"+hoje)
	if sem.Cartoes[1]["valor"] != "-0.55" || sem.Cartoes[1]["valor"] != v06(hoje) {
		t.Fatalf("devolução sem frete: %v / V-06 %s", sem.Cartoes, v06(hoje))
	}
	com := gerarRel(t, c, "/v1/relatorios/comissoes-produtos?"+hoje+"&considerar_frete=sim")
	// (15,60 + 17,73 de frete) x 3,5% = 1,17 estornados.
	if com.Cartoes[1]["valor"] != "-1.17" {
		t.Fatalf("devolução com frete: %v", com.Cartoes)
	}

	// «Ao receber» com devolução do serviço: produto e financeira batem com a V-06.
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": f.v5, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	hojeB := "de=" + br.Hoje() + "&ate=" + br.Hoje() + "&vendedor_id=" + f.bruno
	esperado := v06(hojeB)
	for _, id := range []string{"comissoes-servicos", "comissao-financeira"} {
		r := gerarRel(t, c, "/v1/relatorios/"+id+"?"+hojeB)
		if r.Cartoes[1]["valor"] != esperado || esperado == "0.00" {
			t.Fatalf("%s com devolução: %v / V-06 %s", id, r.Cartoes, esperado)
		}
	}
}
