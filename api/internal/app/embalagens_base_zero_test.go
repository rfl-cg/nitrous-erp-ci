package app_test

import (
	"testing"

	numpkg "nitrous/api/internal/platform/num"
)

// ROB-125: a linha de venda em embalagem cuja quantidade na unidade base arredonda para zero é recusada no lançamento, em vez de cobrar
// o valor cheio e baixar zero de estoque. A conta que ainda dá positivo segue como antes.
func TestVendaEmbalagemQuantidadeBaseZero(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Base Zero")
	x := montarVendas(t, c)
	b := x.b
	r := c.do("POST", "/v1/produtos", produto(b, "Granel", map[string]any{"valor_venda": "10,00", "lojas": []map[string]any{{"loja_id": b.loja, "atual": "100"}}}))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Micro", "MICRO", "0,0001", "", map[string]any{"uso": "venda"})), 201)
	micro := embalagensDe(t, c, p)[0]["id"].(string)

	venda := func(qtd string) resp {
		return c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
			"itens": []map[string]any{{"item_id": p, "quantidade": qtd, "embalagem_id": micro}}})
	}
	// 0,001 × 0,0001 = 0,0000001 → 0,0000 na unidade base: recusa, no campo da linha, e nada baixa
	r = venda("0,001")
	expect(t, r, 422)
	if m := campoErro(r, "itens.0.quantidade"); m != numpkg.MsgQuantidadeBaseZero {
		t.Fatalf("mensagem em itens.0.quantidade = %q", m)
	}
	if s := saldo(t, c, b.loja, p); s != "100" {
		t.Fatalf("a recusa não pode mexer no estoque: %s", s)
	}
	// 5 × 0,0001 = 0,0005 na unidade base: continua valendo, e baixa essa fração
	r = venda("5")
	expect(t, r, 201)
	if q := r.M()["itens"].([]any)[0].(map[string]any)["quantidade"]; q != "0.0005" {
		t.Fatalf("quantidade na unidade base de 5 × 0,0001: %v", q)
	}
}
