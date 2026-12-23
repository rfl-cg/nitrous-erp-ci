package app_test

import "testing"

// Um id repetido no agrupar não pode dobrar os itens do orçamento: cada um entra uma vez, na ordem da primeira aparição.
func TestAgruparIdRepetidoContaCadaOrcamentoUmaVez(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Agrupar id repetido")
	x := montarVendas(t, c)
	o1 := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	o2 := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.coco, "quantidade": "2"}}})
	expect(t, o1, 201)
	expect(t, o2, 201)
	i1, i2 := o1.M()["id"].(string), o2.M()["id"].(string)

	r := c.do("POST", "/v1/orcamentos/agrupar", map[string]any{"ids": []string{i1, i2, i1}})
	expect(t, r, 201)
	if n := len(r.M()["itens"].([]any)); n != 2 {
		t.Fatalf("agrupar com id repetido: esperava 2 itens (um de cada orçamento), veio %d: %s", n, r.Body)
	}
	expect(t, c.do("GET", "/v1/orcamentos/"+i1, nil), 404)
	expect(t, c.do("GET", "/v1/orcamentos/"+i2, nil), 404)
}
