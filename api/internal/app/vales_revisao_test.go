package app_test

import "testing"

func TestValeCancelamentoEReativacaoAtomicos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Vale Cancelamento")
	x := montarVendas(t, c)
	f := formasPorTipo(t, c)
	r := c.do("POST", "/v1/vales-compra", map[string]any{"valor": "15,60"})
	expect(t, r, 201)
	codigo := r.M()["codigo"].(string)
	extra := map[string]any{"parcelas": []map[string]any{{"vencimento": "2026-11-09", "valor": "15,60", "forma_id": f["vale"], "vale_codigo": codigo}}}
	v := vendaArroz(t, c, x, "1", extra)
	id := v["id"].(string)
	trocar := func(nome string, status int) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen[nome]}), status)
	}
	saldoEsperado := func(valor string) {
		t.Helper()
		r := c.do("GET", "/v1/vales-compra/codigo/"+codigo, nil)
		expect(t, r, 200)
		if r.M()["saldo"] != valor {
			t.Fatalf("saldo esperado %s: %s", valor, r.Body)
		}
	}
	trocar("Cancelada", 200)
	saldoEsperado("15.60")
	trocar("Cancelada", 200) // idempotente
	saldoEsperado("15.60")
	// Outro pedido consome o crédito devolvido: reativar deve falhar sem mudar situação/estoque.
	outra := vendaArroz(t, c, x, "1", extra)
	trocar("Concretizada", 409)
	r = c.do("GET", "/v1/vendas/"+id, nil)
	if r.M()["situacao"].(map[string]any)["nome"] != "Cancelada" || saldo(t, c, x.b.loja, x.arroz) != "7" {
		t.Fatalf("reativação recusada deve ser atômica: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []any{outra["id"]}}), 200)
	trocar("Concretizada", 200)
	saldoEsperado("0.00")
	if saldo(t, c, x.b.loja, x.arroz) != "7" {
		t.Fatal("reativar deve baixar uma vez o estoque")
	}
	// A edição completa também deve aplicar a transição de situação.
	extra["cliente_id"], extra["data"], extra["itens"] = x.cliente, "2026-11-09", []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}
	extra["situacao_id"] = x.sitVen["Cancelada"]
	expect(t, c.do("PUT", "/v1/vendas/"+id, extra), 200)
	saldoEsperado("15.60")
	extra["situacao_id"] = x.sitVen["Concretizada"]
	expect(t, c.do("PUT", "/v1/vendas/"+id, extra), 200)
	saldoEsperado("0.00")
}

func TestValeConsumidoPermiteEditarVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Vale Edicao")
	x := montarVendas(t, c)
	f := formasPorTipo(t, c)
	r := c.do("POST", "/v1/vales-compra", map[string]any{"valor": "15,60"})
	expect(t, r, 201)
	codigo := r.M()["codigo"].(string)
	body := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-09", "valor": "15,60", "forma_id": f["vale"], "vale_codigo": codigo}}}
	r = c.do("POST", "/v1/vendas", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	body["observacoes"] = "Observação corrigida"
	r = c.do("PUT", "/v1/vendas/"+id, body)
	expect(t, r, 200)
	if r.M()["observacoes"] != "Observação corrigida" {
		t.Fatalf("edição: %s", r.Body)
	}
	r = c.do("GET", "/v1/vales-compra/codigo/"+codigo, nil)
	if r.M()["saldo"] != "0.00" || len(r.M()["movimentos"].([]any)) != 2 {
		t.Fatalf("editar sem mudar pagamento não pode debitar de novo: %s", r.Body)
	}
}

// O vale-compra é crédito que o cliente já tinha: a parcela paga com ele entra no financeiro já confirmada,
// mesmo com vencimento futuro, e sai junto quando a venda é cancelada.
func TestValeNaVendaNasceConfirmadoNoFinanceiro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Vale Financeiro")
	x := montarVendas(t, c)
	f := formasPorTipo(t, c)
	r := c.do("POST", "/v1/vales-compra", map[string]any{"valor": "15,60"})
	expect(t, r, 201)
	codigo := r.M()["codigo"].(string)
	v := vendaArroz(t, c, x, "1", map[string]any{"situacao_id": x.sitVen["Concretizada"],
		"parcelas": []map[string]any{{"vencimento": "2027-01-10", "valor": "15,60", "forma_id": f["vale"], "vale_codigo": codigo}}})
	id := v["id"].(string)
	cs := contasDaOrigem(t, c, "receber", "venda", id)
	if len(cs) != 1 || cs[0]["status"] != "confirmado" || cs[0]["saldo"] != "0.00" {
		t.Fatalf("parcela paga com vale deve nascer confirmada: %v", cs)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "venda", id)); n != 0 {
		t.Fatalf("cancelar a venda deve estornar a conta do vale: %d", n)
	}
	r = c.do("GET", "/v1/vales-compra/codigo/"+codigo, nil)
	expect(t, r, 200)
	if r.M()["saldo"] != "15.60" {
		t.Fatalf("cancelar devolve o saldo do vale: %s", r.Body)
	}
}
