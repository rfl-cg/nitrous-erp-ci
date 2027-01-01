package app_test

import "testing"

func TestFinanceiroRegressaoParcelasVendasCompras(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Parcelas Origens")
	x := montarVendas(t, c)
	forn := fornecedor(t, c, "04221987000125", "Fornecedor Centavos")
	for _, origem := range []string{"venda", "compra"} {
		t.Run(origem, func(t *testing.T) {
			path := "/v1/vendas"
			body := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "condicao": "parcelado",
				"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "0.03"}}}
			if origem == "compra" {
				path = "/v1/compras-produtos"
				body = map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-08", "forma_pagamento": "parcelado",
					"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "custo_unit": "0.03"}}}
			}
			for _, caso := range []struct {
				nome, a, b, campo string
			}{
				{"frações somando o total", "0,015", "0,015", "parcelas.0.valor"},
				{"fração na segunda parcela", "0.01", "0.0200", "parcelas.1.valor"},
				{"falta um centavo", "0.01", "0.01", "parcelas"},
				{"sobra um centavo", "0.02", "0.02", "parcelas"},
				{"centavos exatos", "0.01", "0.02", ""},
			} {
				t.Run(caso.nome, func(t *testing.T) {
					body["parcelas"] = []map[string]any{{"vencimento": "2099-01-01", "valor": caso.a}, {"vencimento": "2099-02-01", "valor": caso.b}}
					r := c.do("POST", path, body)
					if caso.campo != "" {
						erroFinanceiroCampo(t, r, caso.campo)
						return
					}
					expect(t, r, 201)
					cs := contasDaOrigem(t, c, map[string]string{"venda": "receber", "compra": "pagar"}[origem], origem, r.M()["id"].(string))
					if len(cs) != 2 || cs[0]["valor"] != "0.01" || cs[1]["valor"] != "0.02" {
						t.Fatalf("parcelas financeiras não fecharam o total: %v", cs)
					}
					// «Ver lançamento» usa o tipo da origem para abrir a compra certa
					ver := c.do("GET", "/v1/financeiro/contas-a-"+map[string]string{"venda": "receber", "compra": "pagar"}[origem]+"/"+cs[0]["id"].(string), nil).M()
					if ver["origem_tipo"] != map[string]string{"venda": "", "compra": "produto"}[origem] {
						t.Errorf("origem_tipo: %v", ver["origem_tipo"])
					}
				})
			}
		})
	}
}
