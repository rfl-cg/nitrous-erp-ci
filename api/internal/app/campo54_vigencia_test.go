package app_test

import "testing"

// campo-54: a vigência é filtrada no servidor, pela data do documento (o aparelho repete a conta em `valeEm`).
func TestCampo54VigenciaDaPromocaoNoServidor(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Vigencia Campo")
	x := montarPrecos(t, c)
	criar := func(nome string, prioridade int, inicio, fim string) {
		expect(t, c.do("POST", "/v1/promocoes", map[string]any{"nome": nome, "tipo": "percentual", "escopo": "item", "valor": "10",
			"prioridade": prioridade, "inicio": inicio, "fim": fim, "alvos": []map[string]any{{"item_id": x.arroz}}}), 201)
	}
	criar("Janela", 3, "2026-03-05", "2026-03-10")
	for data, quer := range map[string]string{"2026-03-04": "0.00", "2026-03-05": "3.12", "2026-03-10": "3.12", "2026-03-11": "0.00"} {
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": data, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}})
		expect(t, r, 201)
		if got := r.M()["itens"].([]any)[0].(map[string]any)["desconto_promocao"]; got != quer {
			t.Errorf("%s: desconto de %v, queria %s", data, got, quer)
		}
	}
	// o aparelho não recebe as vencidas, e recebe as que ainda vão começar
	criar("Vencida", 2, "2020-01-01", "2020-01-31")
	criar("Futura", 1, "2099-01-01", "2099-01-31")
	r := c.do("GET", "/v1/campo/regras", nil)
	expect(t, r, 200)
	nomes := map[any]bool{}
	for _, p := range r.M()["promocoes"].([]any) {
		nomes[p.(map[string]any)["nome"]] = true
	}
	if nomes["Vencida"] || !nomes["Futura"] {
		t.Errorf("promoções do aparelho: %v", nomes)
	}
}
