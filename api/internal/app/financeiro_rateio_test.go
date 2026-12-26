package app_test

import "testing"

func TestFinanceiroRegressaoRateioQuatroCasas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Rateio")
	b := montarFin(t, c)
	itens := []map[string]any{{"plano_conta_id": b.despesa, "percentual": "33,3333"}, {"plano_conta_id": b.despesa2, "percentual": "66,6667"}}
	body := map[string]any{"nome": "Rateio preciso", "disponivel_em": "pagar", "itens": itens}
	r := c.do("POST", "/v1/financeiro/tabelas-rateio", body)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	conferir := func(itens []any) {
		t.Helper()
		for i, esperado := range []string{"33.3333", "66.6667"} {
			if itens[i].(map[string]any)["percentual"] != esperado {
				t.Fatalf("rateio arredondado: %v", itens)
			}
		}
	}
	conferir(r.M()["itens"].([]any))
	entrada := func(linhas []any) []map[string]any {
		var out []map[string]any
		for _, linha := range linhas {
			l := linha.(map[string]any)
			out = append(out, map[string]any{"plano_conta_id": l["plano_conta_id"], "percentual": l["percentual"]})
		}
		return out
	}
	for _, tab := range lista(t, c, "/v1/financeiro/tabelas-rateio") {
		if tab["id"] == id {
			conferir(tab["itens"].([]any))
			body["itens"] = entrada(tab["itens"].([]any))
		}
	}
	expect(t, c.do("PUT", "/v1/financeiro/tabelas-rateio/"+id, body), 200)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"valor": "100", "rateio": body["itens"]}))
	expect(t, r, 201)
	path := "/v1/financeiro/contas-a-pagar/" + r.M()["id"].(string)
	l := c.do("GET", path, nil).M()
	conferir(l["rateio"].([]any))
	r = c.do("PUT", path, b.pagar(map[string]any{"valor": "100", "rateio": entrada(l["rateio"].([]any))}))
	expect(t, r, 200)
	conferir(r.M()["rateio"].([]any))
	if r.M()["rateio"].([]any)[0].(map[string]any)["valor"] != "33.33" || r.M()["rateio"].([]any)[1].(map[string]any)["valor"] != "66.67" {
		t.Fatalf("valores do rateio: %s", r.Body)
	}
}
