package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// YT-10: conferência cega no recebimento da compra (extensão da OE-13). A opção é por loja, desligada por padrão.

func ligarConferenciaCega(t *testing.T, c *client, lojas ...string) resp {
	t.Helper()
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	cfg["conferencia_cega_lojas"] = lojas
	return c.do("PUT", "/v1/estoque/configuracoes", cfg)
}

// compraDeDuasLinhas: 10 esponjas a 5,00 e 6 panos a 2,00 («Em aberto»: não lança estoque nem financeiro).
func compraDeDuasLinhas(t *testing.T, x cenarioDevCompra) (id, pano string) {
	t.Helper()
	r := x.c.do("POST", "/v1/produtos", produto(x.b, "Pano", nil))
	expect(t, r, 201)
	pano = r.M()["id"].(string)
	r = x.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto,
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}, {"item_id": pano, "quantidade": "6", "custo_unit": "2,00"}}})
	expect(t, r, 201)
	return r.M()["id"].(string), pano
}

func conferir(x cenarioDevCompra, compra string, itens ...map[string]any) resp {
	return x.c.do("POST", "/v1/compras-produtos/"+compra+"/recebimentos/conferir", map[string]any{"itens": itens})
}

func contado(ordem int, q, avaria string) map[string]any {
	m := map[string]any{"ordem": ordem, "quantidade": q}
	if avaria != "" {
		m["avaria"] = avaria
	}
	return m
}

func TestConferenciaCegaDesligadaPorPadraoNaoMudaNada(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Cega Padrao")
	id := x.comprar(t, x.emAberto)
	m := x.c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M()
	if m["conferencia_cega"] != false || linhaCompra(m, 0)["pedido"] != "10" || linhaCompra(m, 0)["pendente"] != "10" || linhaCompra(m, 0)["recebivel"] != true {
		t.Fatalf("sem a opção, a tela mostra o pedido: %v", m)
	}
	// «receber o restante» segue valendo
	r := x.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true})
	expect(t, r, 201)
	if r.M()["conferencia_cega"] != false || r.M()["itens"].([]any)[0].(map[string]any)["qtd_esperada"] != "" {
		t.Fatalf("recebimento comum: %s", r.Body)
	}
}

func TestConferenciaCegaEscondeOPedidoEExigeContagem(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Cega Fluxo")
	c := x.c
	id, _ := compraDeDuasLinhas(t, x)
	expect(t, ligarConferenciaCega(t, c, x.b.loja), 200)

	m := c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M()
	l0 := linhaCompra(m, 0)
	if m["conferencia_cega"] != true || m["pode_receber"] != true || l0["pedido"] != "" || l0["recebido"] != "" || l0["pendente"] != "" || l0["pendente_estoque"] != "" || l0["recebivel"] != true || l0["nome"] != "Esponja" {
		t.Fatalf("a conferência cega esconde as quantidades: %v", m)
	}

	// o atalho que «confirma tudo» não existe; toda linha precisa de contagem (zero vale)
	r := c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true})
	expect(t, r, 422)
	r = receber(x, id, qtdRec(1, "4"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Pano: informe a contagem") {
		t.Fatalf("linha sem contagem: %s", r.Body)
	}
	expect(t, conferir(x, id, contado(1, "4", "")), 422)
	// contagem negativa e tudo zero
	expect(t, conferir(x, id, contado(1, "-1", ""), contado(2, "0", "")), 422)
	r = receber(x, id, qtdRec(1, "0"), qtdRec(2, "0"))
	expect(t, r, 409)
	if saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatal("nada entra no estoque sem contagem")
	}

	// confirmar a contagem mostra as divergências e NÃO grava nada
	r = conferir(x, id, contado(1, "4", "2 caixas amassadas"), contado(2, "6", ""))
	expect(t, r, 200)
	cf := r.M()
	ls := cf["linhas"].([]any)
	d0, d1 := ls[0].(map[string]any), ls[1].(map[string]any)
	if cf["tem_divergencia"] != true || cf["pode_lancar"] != true || d0["situacao"] != "falta" || d0["pendente"] != "10" || d0["contado"] != "4" || d0["diferenca"] != "-6" || d0["avaria"] != "2 caixas amassadas" || d1["situacao"] != "ok" {
		t.Fatalf("conferência: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "8" || len(contasDaOrigem(t, c, "pagar", "compra", id)) != 0 {
		t.Fatal("conferir não grava estoque nem financeiro")
	}
	var hist []map[string]any
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	if len(hist) != 0 {
		t.Fatalf("conferir não cria recebimento: %v", hist)
	}

	// sobra: avisa e não deixa lançar
	r = conferir(x, id, contado(1, "12", ""), contado(2, "6", ""))
	expect(t, r, 200)
	if r.M()["pode_lancar"] != false || r.M()["linhas"].([]any)[0].(map[string]any)["situacao"] != "sobra" || !strings.Contains(r.M()["motivo"].(string), "excede o pendente de recebimento") {
		t.Fatalf("sobra: %s", r.Body)
	}
	expect(t, receber(x, id, qtdRec(1, "12"), qtdRec(2, "6")), 422)

	// lançar: o estoque entra só do que foi contado; a falta continua pendente; o pano que não chegou deixa a avaria na observação
	r = c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"observacao": "Entrega 1", "itens": []map[string]any{contado(1, "4", "2 caixas amassadas"), contado(2, "0", "molhado")}})
	expect(t, r, 201)
	rec := r.M()
	it := rec["itens"].([]any)[0].(map[string]any)
	if rec["conferencia_cega"] != true || len(rec["itens"].([]any)) != 1 || it["quantidade"] != "4" || it["qtd_esperada"] != "10" || it["avaria"] != "2 caixas amassadas" ||
		!strings.Contains(rec["observacao"].(string), "Entrega 1") || !strings.Contains(rec["observacao"].(string), "Pano: molhado") {
		t.Fatalf("recebimento às cegas: %s", r.Body)
	}
	if saldo(t, c, x.b.loja, x.esponja) != "12" {
		t.Fatalf("entrou o que foi contado: %s", saldo(t, c, x.b.loja, x.esponja))
	}
	if ms := movsCompra(t, h, id); len(ms) != 1 || ms[0] != [3]string{"entrada", "4.000", "5.0000"} {
		t.Fatalf("movimento de estoque: %v", ms)
	}
	if compra := verCompra(t, c, id); compra["recebimento"] != "em_parte" || linhaCompra(compra, 0)["pendente"] != "6" {
		t.Fatalf("a falta segue pendente: %v", compra)
	}
	if len(contasDaOrigem(t, c, "pagar", "compra", id)) != 0 {
		t.Fatal("o financeiro segue as regras de sempre (a situação decide)")
	}
	// o histórico guarda a divergência e o estorno funciona como sempre
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	if len(hist) != 1 || hist[0]["conferencia_cega"] != true {
		t.Fatalf("histórico: %v", hist)
	}
	expect(t, c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos/"+rec["id"].(string)+"/estornar", nil), 200)
	if saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatal("estorno do recebimento cego")
	}

	// desligar volta ao comportamento de antes
	expect(t, ligarConferenciaCega(t, c), 200)
	m = c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M()
	if m["conferencia_cega"] != false || linhaCompra(m, 0)["pedido"] != "10" {
		t.Fatalf("desligada: %v", m)
	}
}

func TestConferenciaCegaSoLojasDaEmpresa(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Cega Loja A")
	y := montarDevCompra(t, h, "Cega Loja B")
	expect(t, ligarConferenciaCega(t, x.c, y.b.loja), 422)
	expect(t, ligarConferenciaCega(t, x.c, "nao-e-uuid"), 422)
	expect(t, ligarConferenciaCega(t, x.c, x.b.loja, x.b.loja), 200) // repetida não quebra
	var cfg map[string]any
	x.c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	if l := cfg["conferencia_cega_lojas"].([]any); len(l) != 1 || l[0] != x.b.loja {
		t.Fatalf("lojas gravadas: %v", cfg["conferencia_cega_lojas"])
	}
	// a outra empresa não foi afetada
	id := y.comprar(t, y.emAberto)
	if m := y.c.do("GET", "/v1/compras-produtos/"+id+"/recebimento", nil).M(); m["conferencia_cega"] != false {
		t.Fatalf("outra empresa: %v", m)
	}
}

func TestMCPConferenciaCega(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Cega MCP")
	c := x.c
	id := x.comprar(t, x.emAberto)
	expect(t, ligarConferenciaCega(t, c, x.b.loja), 200)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_recebimento_compra", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"conferencia_cega":true`) || !strings.Contains(textoMCP(res), `"pedido":""`) {
		t.Fatalf("consultar às cegas: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "conferir_recebimento_compra", Arguments: map[string]any{"compra_id": id, "itens": []map[string]any{contado(1, "7", "caixa rasgada")}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"situacao":"falta"`) || !strings.Contains(textoMCP(res), `"pode_lancar":true`) {
		t.Fatalf("conferir_recebimento_compra: %s", textoMCP(res))
	}
	if saldo(t, c, x.b.loja, x.esponja) != "8" {
		t.Fatal("conferir não grava")
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_recebimento_compra", Arguments: map[string]any{"compra_id": id, "restante": true}})
	if !res.IsError {
		t.Fatalf("restante não vale na conferência cega: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "registrar_recebimento_compra", Arguments: map[string]any{"compra_id": id, "itens": []map[string]any{contado(1, "7", "caixa rasgada")}}})
	if res.IsError || !strings.Contains(textoMCP(res), `"qtd_esperada":"10"`) || saldo(t, c, x.b.loja, x.esponja) != "15" {
		t.Fatalf("registrar às cegas: %s", textoMCP(res))
	}
}

// Rafael (28/11): com a conferência cega ligada, as quantidades ficam escondidas em TODA parte até a contagem ser confirmada: a lista
// «a chegar», o detalhe da compra (HTTP e MCP) e a mensagem de erro de contagem a mais. Só a gerência (estoque.auxiliares.editar) vê a compra.
func TestConferenciaCegaEscondeQuantidadesEmTodoLugar(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Cega Tudo")
	c := x.c
	id := x.comprar(t, x.emAberto)
	expect(t, ligarConferenciaCega(t, c, x.b.loja), 200)

	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Conferentes", "permissoes": []string{"estoque.compras.ver", "estoque.compras.editar", "config.chaves_api", "relatorios.estoque.ver", "vendas.devolucoes.ver"}})
	expect(t, r, 201)
	grupo := r.M()["id"]
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Conferente Cego", "email": "conferente.cego@nitrous.test", "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "conferente-123"}}), 201)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "conferente.cego@nitrous.test", "senha": "conferente-123"})
	expect(t, r, 200)
	u := &client{h: h, token: r.M()["access_token"].(string)}

	// detalhe da compra: quem recebe não vê as quantidades; a gerência (dono) vê
	d := u.do("GET", "/v1/compras-produtos/"+id, nil).M()
	l0 := linhaCompra(d, 0)
	if d["quantidades_ocultas"] != true || l0["quantidade"] != "" || l0["recebida"] != "" || l0["pendente"] != "" || l0["subtotal"] != "" || l0["nome"] != "Esponja" {
		t.Fatalf("detalhe da compra para quem recebe: %v", d)
	}
	if d["total"] != "" || d["total_itens"] != "" || d["frete"] != "" || d["desconto"] != "" || l0["custo_unit"] != "" || l0["desconto"] != "" {
		t.Fatalf("valores da compra escondidos: %v", d)
	}
	for _, p := range d["parcelas"].([]any) {
		if p.(map[string]any)["valor"] != "" {
			t.Fatalf("parcela revela o valor: %v", p)
		}
	}
	if g := verCompra(t, c, id); g["quantidades_ocultas"] != false || linhaCompra(g, 0)["quantidade"] != "10" || g["total"] != "50.00" || linhaCompra(g, 0)["custo_unit"] != "5.00" {
		t.Fatalf("a gerência vê a compra: %v", g)
	}
	// lista de compras: a linha de quem recebe vem sem total; a gerência vê
	var lc struct {
		Items []map[string]any `json:"items"`
	}
	r = u.do("GET", "/v1/compras-produtos", nil)
	r.JSON(&lc)
	if len(lc.Items) != 1 || lc.Items[0]["total"] != "" || lc.Items[0]["valores_ocultos"] != true {
		t.Fatalf("lista de compras às cegas: %v", lc.Items)
	}
	c.do("GET", "/v1/compras-produtos", nil).JSON(&lc)
	if lc.Items[0]["total"] != "50.00" || lc.Items[0]["valores_ocultos"] != false {
		t.Fatalf("lista da gerência: %v", lc.Items)
	}

	// a chegar: ninguém vê pedido, recebido nem falta
	var l struct {
		Items []map[string]any `json:"items"`
	}
	u.do("GET", "/v1/compras-produtos/a-chegar", nil).JSON(&l)
	if len(l.Items) != 1 || l.Items[0]["pedido"] != "" || l.Items[0]["recebido"] != "" || l.Items[0]["falta"] != "" || l.Items[0]["falta_estoque"] != "" || l.Items[0]["nome"] != "Esponja" {
		t.Fatalf("a chegar às cegas: %v", l.Items)
	}
	c.do("GET", "/v1/compras-produtos/a-chegar", nil).JSON(&l)
	if len(l.Items) != 1 || l.Items[0]["pedido"] != "10" || l.Items[0]["falta"] != "10" {
		t.Fatalf("a gerência vê o a chegar: %v", l.Items)
	}

	// editar a compra escondida: recusado no servidor para quem não é da gerência (422); a gerência edita
	corpo := map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-05", "situacao_id": x.emAberto, "forma_pagamento": "avista",
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "10", "custo_unit": "5,00"}}}
	r = u.do("PUT", "/v1/compras-produtos/"+id, corpo)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "conferência cega") {
		t.Fatalf("mensagem da edição recusada: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+id, corpo), 200)

	// relatórios de compras: a compra que espera mercadoria some para quem não é da gerência nem do Financeiro
	rel := "/v1/relatorios/compras?loja_id=todas&de=2026-11-01&ate=2026-11-30"
	if got := gerarRel(t, u, rel); got.Total != 0 {
		t.Fatalf("relatório de compras às cegas: %+v", got)
	}
	if got := gerarRel(t, c, rel); got.Total != 1 {
		t.Fatalf("a gerência vê o relatório: %+v", got)
	}
	if got := gerarRel(t, u, "/v1/relatorios/produtos-comprados?loja_id=todas&de=2026-11-01&ate=2026-11-30"); got.Total != 0 {
		t.Fatalf("produtos comprados às cegas: %+v", got)
	}

	// sugestão de reposição: o que falta chegar e o custo estimado ficam escondidos
	rp := u.do("GET", "/v1/estoque/reposicao", nil)
	if rp.Status == 200 {
		for _, g := range rp.M()["grupos"].([]any) {
			for _, it := range g.(map[string]any)["itens"].([]any) {
				m := it.(map[string]any)
				if m["a_chegar"] != "" || m["custo_unit"] != "" || m["valor"] != "" {
					t.Fatalf("reposição às cegas: %v", m)
				}
			}
		}
		if rp.M()["total"] != "" {
			t.Fatalf("total da reposição: %v", rp.M()["total"])
		}
	}

	// devolução ao fornecedor: nada chegou, nada a devolver; o pedido não aparece
	dv := u.do("GET", "/v1/compras-produtos/"+id+"/devolucao", nil)
	expect(t, dv, 200)
	if dv.M()["total"] != "" || linhaCompra(dv.M(), 0)["comprado"] != "0" || linhaCompra(dv.M(), 0)["valor"] != "" || linhaCompra(dv.M(), 0)["valor_unit"] != "" {
		t.Fatalf("devolução às cegas: %s", dv.Body)
	}
	if g := c.do("GET", "/v1/compras-produtos/"+id+"/devolucao", nil).M(); linhaCompra(g, 0)["comprado"] != "10" {
		t.Fatalf("a gerência vê o comprado: %v", g)
	}

	// contagem a mais: mensagem neutra, sem o pedido nem o que falta
	r = u.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"itens": []map[string]any{qtdRec(1, "12")}})
	expect(t, r, 422)
	if strings.Contains(string(r.Body), "é possível receber no máximo") || strings.Contains(string(r.Body), "pedido") || strings.Contains(string(r.Body), "10") {
		t.Fatalf("a mensagem da contagem a mais não pode revelar o pedido: %s", r.Body)
	}
	if !strings.Contains(string(r.Body), "excede o esperado pela compra") {
		t.Fatalf("mensagem neutra: %s", r.Body)
	}

	// MCP: ver_compra segue a mesma regra, e listar_a_chegar também
	s := h.sessaoMCP(t, u)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "ver_compra", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"quantidades_ocultas":true`) || !strings.Contains(textoMCP(res), `"quantidade":""`) || strings.Contains(textoMCP(res), `"quantidade":"10"`) || !strings.Contains(textoMCP(res), `"total":""`) || strings.Contains(textoMCP(res), "50.00") {
		t.Fatalf("ver_compra às cegas: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_a_chegar", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), `"pedido":""`) || strings.Contains(textoMCP(res), `"falta":"10"`) {
		t.Fatalf("listar_a_chegar às cegas: %s", textoMCP(res))
	}

	// o custo unitário do recebimento (dá o valor da compra) também fica escondido de quem não é da gerência
	expect(t, receber(x, id, qtdRec(1, "3")), 201)
	var hist []map[string]any
	u.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	if len(hist) != 1 || hist[0]["itens"].([]any)[0].(map[string]any)["custo_unit"] != "" {
		t.Fatalf("custo do recebimento: %v", hist)
	}
	c.do("GET", "/v1/compras-produtos/"+id+"/recebimentos", nil).JSON(&hist)
	if hist[0]["itens"].([]any)[0].(map[string]any)["custo_unit"] == "" {
		t.Fatalf("a gerência vê o custo: %v", hist)
	}
	expect(t, receber(x, id, qtdRec(1, "7")), 201)

	// depois de tudo recebido a compra volta a mostrar as quantidades
	if d = u.do("GET", "/v1/compras-produtos/"+id, nil).M(); d["quantidades_ocultas"] != false || linhaCompra(d, 0)["quantidade"] != "10" {
		t.Fatalf("compra recebida: %v", d)
	}
}
