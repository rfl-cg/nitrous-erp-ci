package app_test

import (
	"strings"
	"testing"
)

// A resposta guardada para repetição vem sem máscara: quem não tem relatorios.custos.ver não pode receber custo,
// lucro nem margem na repetição (Idempotent-Replayed: true), como não recebe na criação (OE-03).
func TestIdempotencyKeyRepeticaoOcultaCustoW04(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Idem Custo W04")
	x := montarVendas(t, c)
	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "15,60"}}}

	// quem vê custo recebe o custo na criação e na repetição
	a1 := c.doChave("POST", "/v1/vendas", "custo-admin", corpo)
	expect(t, a1, 201)
	a2 := c.doChave("POST", "/v1/vendas", "custo-admin", corpo)
	expect(t, a2, 201)
	if a1.M()["custo_visivel"] != true || a2.M()["custo_visivel"] != true || a2.M()["lucro"] != "7.20" || a2.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("quem vê custo: %s", a2.Body)
	}

	u := usuarioComLojas(t, h, c, "Vendedor Idem W04", []string{"vendas.vendas.ver", "vendas.vendas.criar", "cadastros.clientes.ver", "itens.produtos.ver", "vendas.auxiliares.ver"}, []string{x.b.loja})
	semCusto := func(r resp, rotulo string) {
		t.Helper()
		m := r.M()
		it := m["itens"].([]any)[0].(map[string]any)
		if m["custo_visivel"] != false || m["custo_total"] != "" || m["lucro"] != "" || m["margem_pct"] != "" ||
			it["custo_unit"] != "" || it["custo_total"] != "" || it["lucro"] != "" || it["margem_pct"] != "" || it["abaixo_custo"] != false {
			t.Fatalf("%s: custo vazou para quem não vê: %s", rotulo, r.Body)
		}
		if strings.Contains(string(r.Body), "12.00") || strings.Contains(string(r.Body), "7.20") {
			t.Fatalf("%s: custo ou lucro no corpo: %s", rotulo, r.Body)
		}
	}
	r1 := u.doChave("POST", "/v1/vendas", "custo-vendedor", corpo)
	expect(t, r1, 201)
	semCusto(r1, "criação")
	r2 := u.doChave("POST", "/v1/vendas", "custo-vendedor", corpo)
	expect(t, r2, 201)
	if r2.Header.Get("Idempotent-Replayed") != "true" || r2.M()["id"] != r1.M()["id"] {
		t.Fatalf("não foi repetição: %s", r2.Body)
	}
	semCusto(r2, "repetição")

}

// Quem não pode criar recebe 403 mesmo com chave inválida ou corpo com membros repetidos (que seriam 422).
func TestIdempotencyKeyPermissaoVenceValidacaoW04(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Idem Perm W04")
	x := montarVendas(t, c)
	u := usuarioComLojas(t, h, c, "Leitor Idem W04", []string{"vendas.vendas.ver"}, []string{x.b.loja})
	ok := []byte(`{"cliente_id":"` + x.cliente + `","data":"2026-11-08","itens":[{"item_id":"` + x.arroz + `","quantidade":"1"}]}`)
	duplicado := []byte(strings.Replace(string(ok), `"data":`, `"data":"2026-11-07","data":`, 1))
	expect(t, u.doRaw("POST", "/v1/vendas", "application/json", "chave-ok", ok), 403)
	expect(t, u.doRaw("POST", "/v1/vendas", "application/json", "chave-ok", duplicado), 403)
	expect(t, u.doRaw("POST", "/v1/vendas", "application/json", "chave com espaço", ok), 403)
	// quem pode criar continua recebendo 422
	expect(t, c.doRaw("POST", "/v1/vendas", "application/json", "chave-ok", duplicado), 422)
	expect(t, c.doRaw("POST", "/v1/vendas", "application/json", "chave com espaço", ok), 422)
}
