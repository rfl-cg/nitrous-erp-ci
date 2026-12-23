package app_test

import (
	"strings"
	"testing"
)

// OE-06: o limite de crédito conta as vendas aprovadas que ainda não lançaram financeiro e aceita a liberação pontual do gerente.
func TestLimiteCreditoComprometidoELiberacaoDoGerente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Limite OE06")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Aprovada", "cor": "azul", "lanca_estoque": true})
	expect(t, r, 201)
	aprovada := r.M()["id"]
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Faturada", "cor": "verde", "lanca_financeiro": true})
	expect(t, r, 201)
	faturada := r.M()["id"]
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente Limite", "email": "oe06.gerente@nitrous.test", "lojas": []string{x.b.loja}, "codigo_gerente": "4321", "acesso": map[string]any{"permitir": false}}), 201)

	ficha := c.do("GET", "/v1/clientes/"+x.cliente, nil).M()
	for _, k := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"} {
		delete(ficha, k)
	}
	ficha["limite_credito"], ficha["permite_exceder_limite"] = "100", false
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, ficha), 200)

	vender := func(sit any, extra map[string]any) resp {
		body := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": sit,
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "60"}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": "60", "forma_id": x.formaDinheiro}}}
		for k, v := range extra {
			body[k] = v
		}
		return c.do("POST", "/v1/vendas", body)
	}

	// 60 aprovados (baixou estoque, sem financeiro): não é dívida, mas já compromete o limite
	expect(t, vender(aprovada, nil), 201)
	if f := c.do("GET", "/v1/clientes/"+x.cliente, nil).M(); f["limite_comprometido"] != "60.00" || f["limite_em_uso"] != "0.00" {
		t.Fatalf("comprometido na ficha: %v %v", f["limite_comprometido"], f["limite_em_uso"])
	}
	// a próxima venda de 60 que lança financeiro estoura 100 (60 comprometidos + 60)
	r = vender(faturada, nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "vendas aprovadas ainda sem financeiro") {
		t.Fatalf("mensagem do bloqueio: %s", r.Body)
	}
	// código errado não libera; o certo libera só esta venda, com registro de quem liberou
	expect(t, vender(faturada, map[string]any{"codigo_gerente": "0000"}), 409)
	r = vender(faturada, map[string]any{"codigo_gerente": "4321"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var ev []map[string]any
	c.do("GET", "/v1/vendas/"+id+"/eventos", nil).JSON(&ev)
	achou := false
	for _, e := range ev {
		if e["acao"] == "limite_liberado" && e["dados"].(map[string]any)["liberado_por"] == "Gerente Limite" {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("liberação do limite sem registro: %v", ev)
	}
	liberouLimite := func(vendaID string) {
		t.Helper()
		var v map[string]any
		expect(t, c.do("GET", "/v1/vendas/"+vendaID, nil), 200)
		c.do("GET", "/v1/vendas/"+vendaID, nil).JSON(&v)
		n := 0
		for _, l := range v["liberacoes"].([]any) {
			if x := l.(map[string]any); x["regra"] == "limite_credito" && x["liberado_por"] == "Gerente Limite" {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("GER-01: esperava 1 liberação do limite de crédito, veio %d: %v", n, v["liberacoes"])
		}
	}
	liberouLimite(id)
	for _, e := range ev { // o histórico não ganha uma segunda entrada para a mesma liberação
		if e["acao"] == "liberacao_gerente" {
			t.Fatalf("liberação do limite duplicada no histórico: %v", ev)
		}
	}
	// a liberação não fica no cadastro: a venda seguinte volta a ser barrada
	expect(t, vender(faturada, nil), 409)
	// mudar a situação com código também libera (MCP e API usam o mesmo caminho)
	r = vender(aprovada, map[string]any{"codigo_gerente": "4321"})
	expect(t, r, 201)
	outra := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/vendas/"+outra+"/situacao", map[string]any{"situacao_id": faturada}), 409)
	expect(t, c.do("PUT", "/v1/vendas/"+outra+"/situacao", map[string]any{"situacao_id": faturada, "codigo_gerente": "4321"}), 200)
	liberouLimite(outra)
}

// OE-06: o comprometido conta só a parte a prazo das vendas aprovadas; o que foi pago no ato, a venda que já lançou
// financeiro (sem contar em dobro) e a venda cancelada não consomem o limite.
func TestLimiteCreditoComprometidoSoParteAPrazo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Limite OE06 Prazo")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/formas-pagamento/"+forma["pix"], map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
	r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Aprovada", "cor": "azul", "lanca_estoque": true})
	expect(t, r, 201)
	aprovada := r.M()["id"]
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Estoque e financeiro", "cor": "verde", "lanca_estoque": true, "lanca_financeiro": true})
	expect(t, r, 201)
	ambas := r.M()["id"]

	ficha := c.do("GET", "/v1/clientes/"+x.cliente, nil).M()
	for _, k := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"} {
		delete(ficha, k)
	}
	ficha["limite_credito"], ficha["permite_exceder_limite"] = "100", false
	expect(t, c.do("PUT", "/v1/clientes/"+x.cliente, ficha), 200)
	vender := func(sit any, forma, venc string) resp {
		return c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": sit,
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "60"}},
			"parcelas": []map[string]any{{"vencimento": venc, "valor": "60", "forma_id": forma}}})
	}
	credito := func() (string, string) {
		f := c.do("GET", "/v1/clientes/"+x.cliente, nil).M()
		return f["limite_comprometido"].(string), f["limite_em_uso"].(string)
	}

	// aprovada e paga no ato (Pix vencido/hoje, confirma sozinho): não ocupa o limite
	expect(t, vender(aprovada, forma["pix"], "2026-11-08"), 201)
	if comp, uso := credito(); comp != "0.00" || uso != "0.00" {
		t.Fatalf("venda paga no ato comprometeu o limite: %s %s", comp, uso)
	}
	// por isso uma venda a prazo de 60 ainda cabe nos 100; e a situação que baixa estoque e lança financeiro não conta em dobro
	r = vender(ambas, x.formaDinheiro, "2099-01-01")
	expect(t, r, 201)
	if comp, uso := credito(); comp != "0.00" || uso != "60.00" {
		t.Fatalf("estoque+financeiro em dobro: comprometido %s, em uso %s", comp, uso)
	}
	// a parte a prazo de uma venda aprovada conta; cancelar devolve o limite
	r = vender(aprovada, x.formaDinheiro, "2099-01-01")
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if comp, uso := credito(); comp != "60.00" || uso != "60.00" {
		t.Fatalf("parte a prazo: comprometido %s, em uso %s", comp, uso)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if comp, _ := credito(); comp != "0.00" {
		t.Fatalf("venda cancelada ainda compromete: %s", comp)
	}
}
