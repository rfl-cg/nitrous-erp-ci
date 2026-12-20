package app_test

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// opcionais faz o PUT público com a escolha do cliente.
func opcionais(h *harness, tok string, escolhas ...map[string]any) resp {
	h.t.Helper()
	return h.anon().do("PUT", "/v1/publico/pedidos/"+tok+"/opcionais", map[string]any{"escolhas": escolhas})
}

func itensRes(r resp) []any { return r.M()["itens"].([]any) }

// ORC-03: a linha opcional aparece para o cliente e só soma depois que ele marca; o total recalcula; ao gerar a venda só
// o aceito fica.
func TestOrcamentoOpcionais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Opcionais")
	x := montarVendas(t, c)

	orc := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{
		{"item_id": x.arroz, "quantidade": "2", "valor_unit": "10.00"},
		{"item_id": x.limao, "quantidade": "1", "valor_unit": "50.00", "opcional": true},
	}}
	r := c.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	if r.M()["total"] != "20.00" {
		t.Fatalf("opcional não aceito não soma: %v", r.M()["total"])
	}
	li := itensRes(r)[1].(map[string]any)
	if li["opcional"] != true || li["opcional_aceito"] != nil || li["subtotal"] != "50.00" {
		t.Fatalf("linha opcional: %v", li)
	}

	// o link mostra a linha, marcada como opcional e fora do total
	pub := h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil)
	expect(t, pub, 200)
	pi := itensRes(pub)
	if len(pi) != 2 || pub.M()["total"] != "20.00" || pi[1].(map[string]any)["opcional"] != true || pi[1].(map[string]any)["aceito"] != false || pi[1].(map[string]any)["ordem"].(float64) != 2 {
		t.Fatalf("link: %s", pub.Body)
	}
	hash0 := assinaturaDe(pub)["hash_atual"]

	// só a linha opcional do próprio documento pode ser marcada
	expect(t, opcionais(h, tok, map[string]any{"ordem": 1, "aceito": true}), 422)
	expect(t, opcionais(h, tok, map[string]any{"ordem": 9, "aceito": true}), 422)
	expect(t, opcionais(h, "naoexiste123", map[string]any{"ordem": 2, "aceito": true}), 404)

	// marcar: o total recalcula e o hash do aceite muda
	r = opcionais(h, tok, map[string]any{"ordem": 2, "aceito": true})
	expect(t, r, 200)
	if r.M()["total"] != "70.00" || r.M()["total_produtos"] != "70.00" || itensRes(r)[1].(map[string]any)["aceito"] != true {
		t.Fatalf("marcado: %s", r.Body)
	}
	if assinaturaDe(r)["hash_atual"] == hash0 {
		t.Fatal("o hash do aceite tem de cobrir o que o cliente marcou")
	}
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	if r.M()["total"] != "70.00" || itensRes(r)[1].(map[string]any)["opcional_aceito"] != true {
		t.Fatalf("tela interna: %s", r.Body)
	}
	// desmarcar volta ao total fechado e ao hash de antes
	r = opcionais(h, tok, map[string]any{"ordem": 2, "aceito": false})
	expect(t, r, 200)
	if r.M()["total"] != "20.00" || assinaturaDe(r)["hash_atual"] != hash0 {
		t.Fatalf("desmarcado: %s", r.Body)
	}

	// venda gerada leva só o aceito: nada marcado = a linha some (com registro na linha do tempo)
	r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
	expect(t, r, 200)
	if len(itensRes(r)) != 1 || r.M()["total"] != "20.00" {
		t.Fatalf("venda sem opcional: %s", r.Body)
	}
	expect(t, opcionais(h, tok, map[string]any{"ordem": 1, "aceito": true}), 409) // depois de virar venda, o link não muda mais

	// outro orçamento: marcado, a linha entra na venda como linha normal
	r = c.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 201)
	id2, tok2 := r.M()["id"].(string), r.M()["token"].(string)
	expect(t, opcionais(h, tok2, map[string]any{"ordem": 2, "aceito": true}), 200)
	r = c.do("POST", "/v1/orcamentos/"+id2+"/gerar-venda", map[string]any{})
	expect(t, r, 200)
	if len(itensRes(r)) != 2 || r.M()["total"] != "70.00" {
		t.Fatalf("venda com opcional aceito: %s", r.Body)
	}

	// a venda não aceita linha opcional pendente
	vend := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "opcional": true}}}
	expect(t, c.do("POST", "/v1/vendas", vend), 422)

	// isolamento: outra empresa não enxerga o orçamento
	c2, _ := h.empresa("Outra Loja Opcionais")
	expect(t, c2.do("GET", "/v1/orcamentos/"+id2, nil), 404)
}

// Orçamento sem opcional continua igual: nada vira opcional e a rota do link recusa.
func TestOrcamentoSemOpcional(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Sem Opcional")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "10.00"}}})
	expect(t, r, 201)
	tok := r.M()["token"].(string)
	if r.M()["total"] != "20.00" || itensRes(r)[0].(map[string]any)["opcional"] != false {
		t.Fatalf("orçamento fechado: %s", r.Body)
	}
	expect(t, opcionais(h, tok, map[string]any{"ordem": 1, "aceito": true}), 422)
}

// O aceite cobre o que o cliente marcou: marcar ou desmarcar depois de assinar deixa o documento «alterado».
func TestOrcamentoOpcionaisAssinatura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Opcionais Assina")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{
		{"item_id": x.arroz, "quantidade": "2", "valor_unit": "10.00"},
		{"item_id": x.limao, "quantidade": "1", "valor_unit": "50.00", "opcional": true},
	}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	sit := r.M()["situacao"].(map[string]any)["id"].(string)
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+sit)

	r = opcionais(h, tok, map[string]any{"ordem": 2, "aceito": true})
	expect(t, r, 200)
	dados := map[string]any{"nome": "Maria da Silva", "concordo": true, "hash": assinaturaDe(r)["hash_atual"]}
	expect(t, aceite(h, "/v1/publico/pedidos/"+tok+"/assinar", dados), 200)
	a := assinaturaDe(c.do("GET", "/v1/orcamentos/"+id, nil))
	if a["estado"] != "assinado" {
		t.Fatalf("assinado: %v", a)
	}
	expect(t, opcionais(h, tok, map[string]any{"ordem": 2, "aceito": false}), 200)
	a = assinaturaDe(c.do("GET", "/v1/orcamentos/"+id, nil))
	if a["estado"] != "alterado" || !strings.Contains(a["texto"].(string), "alterado") {
		t.Fatalf("desmarcar depois de assinar tem de alterar o documento: %v", a)
	}
}

// somaParcelas soma o valor das parcelas de um documento (JSON) e devolve também quantas são.
func somaParcelas(t *testing.T, r resp) (decimal.Decimal, int) {
	t.Helper()
	ps := r.M()["parcelas"].([]any)
	s := decimal.Zero
	for _, p := range ps {
		s = s.Add(decimal.RequireFromString(p.(map[string]any)["valor"].(string)))
	}
	return s, len(ps)
}

func orcOpc(x cenarioVenda, extra map[string]any) map[string]any {
	o := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{
		{"item_id": x.arroz, "quantidade": "2", "valor_unit": "10.00"},
		{"item_id": x.limao, "quantidade": "1", "valor_unit": "50.00", "opcional": true},
	}}
	for k, v := range extra {
		o[k] = v
	}
	return o
}

// As parcelas acompanham o total: proporção mantida, a última absorve o centavo, a soma sempre fecha.
func TestOrcamentoOpcionaisParcelas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Opcionais Parcelas")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", orcOpc(x, map[string]any{"condicao": "parcelado", "parcelas": []map[string]any{
		{"vencimento": "2026-12-09", "valor": "6.67"}, {"vencimento": "2027-01-09", "valor": "6.67"}, {"vencimento": "2027-02-09", "valor": "6.66"},
	}}))
	expect(t, r, 201)
	tok, id := r.M()["token"].(string), r.M()["id"].(string)
	r = opcionais(h, tok, map[string]any{"ordem": 2, "aceito": true})
	expect(t, r, 200)
	if s, n := somaParcelas(t, r); !s.Equal(decimal.RequireFromString("70.00")) || n != 3 {
		t.Fatalf("parcelas depois de marcar: %s (%d) %s", s, n, r.Body)
	}
	r = opcionais(h, tok, map[string]any{"ordem": 2, "aceito": false})
	expect(t, r, 200)
	if s, n := somaParcelas(t, r); !s.Equal(decimal.RequireFromString("20.00")) || n != 3 {
		t.Fatalf("parcelas depois de desmarcar: %s (%d)", s, n)
	}
	if s, _ := somaParcelas(t, c.do("GET", "/v1/orcamentos/"+id, nil)); !s.Equal(decimal.RequireFromString("20.00")) {
		t.Fatalf("parcelas gravadas: %s", s)
	}
}

// Orçamento só com opcionais começa em zero e o aceite leva o total (e a parcela) ao valor da linha.
func TestOrcamentoSoOpcionais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja So Opcionais")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{
		{"item_id": x.limao, "quantidade": "1", "valor_unit": "50.00", "opcional": true},
	}})
	expect(t, r, 201)
	tok := r.M()["token"].(string)
	if r.M()["total"] != "0.00" {
		t.Fatalf("total: %v", r.M()["total"])
	}
	r = opcionais(h, tok, map[string]any{"ordem": 1, "aceito": true})
	expect(t, r, 200)
	if s, _ := somaParcelas(t, r); r.M()["total"] != "50.00" || !s.Equal(decimal.RequireFromString("50.00")) {
		t.Fatalf("aceito: %s", r.Body)
	}
	r = opcionais(h, tok, map[string]any{"ordem": 1, "aceito": false})
	expect(t, r, 200)
	if s, n := somaParcelas(t, r); r.M()["total"] != "0.00" || !s.IsZero() || n != 1 {
		t.Fatalf("desmarcado: %s", r.Body)
	}
}

// Desconto geral em % incide só sobre o que conta; documento cancelado não aceita escolha.
func TestOrcamentoOpcionaisDescontoECancelado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Opcionais Desc")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", orcOpc(x, map[string]any{"desconto": "10", "desconto_tipo": "percentual"}))
	expect(t, r, 201)
	tok, id := r.M()["token"].(string), r.M()["id"].(string)
	if r.M()["total"] != "18.00" {
		t.Fatalf("total com 10%%: %v", r.M()["total"])
	}
	r = opcionais(h, tok, map[string]any{"ordem": 2, "aceito": true})
	expect(t, r, 200)
	if r.M()["total"] != "63.00" || r.M()["desconto"] != "7.00" {
		t.Fatalf("70 com 10%%: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/orcamentos/"+id+"/situacao", map[string]any{"situacao_id": x.sitOrc["Cancelado"]}), 200)
	r = opcionais(h, tok, map[string]any{"ordem": 2, "aceito": false})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "cancelado") {
		t.Fatalf("recusa: %s", r.Body)
	}
}

// Duplicado: a assinatura do aviso ignora o opcional não aceito.
func TestOrcamentoOpcionaisAvisoDuplicado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Opcionais Dup")
	x := montarVendas(t, c)
	expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "10.00"}}}), 201)
	r := c.do("POST", "/v1/orcamentos", orcOpc(x, nil))
	expect(t, r, 201)
	if !strings.Contains(string(r.Body), "mesmos produtos") {
		t.Fatalf("o orçamento com opcional não aceito deve ser tratado como igual ao fechado: %s", r.Body)
	}
}
