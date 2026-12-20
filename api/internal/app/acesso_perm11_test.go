package app_test

import "testing"

func TestAcessoPERM11Ajuste(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Ajuste Onze")
	c := x.k.dono
	expect(t, limites8(c, "empresa", "", linha8("estoque.ajuste_valor", "teto", "", "1")), 200)
	ajustar := func() resp {
		return c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": x.k.x.arroz, "quantidade": "1"}}})
	}
	expect(t, ajustar(), 201)
	antes := saldo(t, c, x.k.loja, x.k.x.arroz)
	x.modo(`{"estoque":"ativo"}`)
	expect(t, ajustar(), 409)
	if saldo(t, c, x.k.loja, x.k.x.arroz) != antes {
		t.Fatal("o ajuste recusado alterou o saldo")
	}
}
