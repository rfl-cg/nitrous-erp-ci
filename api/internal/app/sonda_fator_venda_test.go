package app_test

import "testing"

// Sonda (não vai para o repositório): a venda salva de novo depois de a caixa mudar de 12 para 6.
func TestSondaFatorVenda(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Sonda Fator")
	x := montarVendas(t, c)
	b := x.b
	r := c.do("POST", "/v1/produtos", produto(b, "Biscoito", map[string]any{"valor_venda": "1,70", "lojas": []map[string]any{{"loja_id": b.loja, "atual": "100"}}}))
	expect(t, r, 201)
	p := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/produtos/"+p+"/embalagens", emb("Caixa", "CX", "12", "", map[string]any{"preco_venda": "20,00", "uso": "venda"})), 201)
	cx := embalagensDe(t, c, p)[0]["id"].(string)
	linha := map[string]any{"item_id": p, "quantidade": "2", "embalagem_id": cx}
	for _, rota := range []string{"vendas", "orcamentos"} {
		r = c.do("POST", "/v1/"+rota, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{linha}})
		expect(t, r, 201)
		id := r.M()["id"].(string)
		antes := r.M()["itens"].([]any)[0].(map[string]any)
		saldoAntes := saldo(t, c, b.loja, p)
		expect(t, c.do("PUT", "/v1/produtos/"+p+"/embalagens/"+cx, emb("Caixa", "CX", "6", "", map[string]any{"preco_venda": "20,00", "uso": "venda"})), 200)
		r = c.do("PUT", "/v1/"+rota+"/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": "so a observacao", "itens": []map[string]any{linha}})
		expect(t, r, 200)
		d := r.M()["itens"].([]any)[0].(map[string]any)
		t.Errorf("SONDA %s: quantidade %v -> %v, fator %v -> %v, saldo %v -> %v, total %v", rota, antes["quantidade"], d["quantidade"], antes["embalagem_fator"], d["embalagem_fator"], saldoAntes, saldo(t, c, b.loja, p), r.M()["total"])
		expect(t, c.do("PUT", "/v1/produtos/"+p+"/embalagens/"+cx, emb("Caixa", "CX", "12", "", map[string]any{"preco_venda": "20,00", "uso": "venda"})), 200)
	}
}
