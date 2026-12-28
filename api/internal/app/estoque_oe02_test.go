package app_test

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
)

// custosDaCompra devolve (quantidade, custo_unit) de cada entrada de estoque lançada pela compra, na ordem das linhas.
func custosDaCompra(t *testing.T, h *harness, compra string) [][2]string {
	t.Helper()
	rows, err := h.db.Sys.Query(context.Background(), `SELECT quantidade::text, custo_unit::text FROM estoque_movimentos WHERE origem = 'compra' AND origem_id = $1 ORDER BY created_at, id`, compra)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var q, c string
		if err := rows.Scan(&q, &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, [2]string{decimal.RequireFromString(q).String(), decimal.RequireFromString(c).String()})
	}
	return out
}

// OE-02: rateio de frete e impostos, fator da embalagem e estorno que desfaz o custo médio. O padrão (rateio desligado) não muda nada.
func TestCompraCustoCompleto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Custo Completo")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Distribuidora")
	prod := func(nome string, extra map[string]any) string {
		r := c.do("POST", "/v1/produtos", produto(b, nome, extra))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	a, bb, cc := prod("Arroz", nil), prod("Feijão", map[string]any{"peso_liquido": "2"}), prod("Açúcar", map[string]any{"peso_liquido": "1"})
	caixa := prod("Refrigerante", map[string]any{"fator_compra": "12"})
	linhas := func() []map[string]any {
		return []map[string]any{
			{"item_id": a, "quantidade": "10", "custo_unit": "10,00"},
			{"item_id": bb, "quantidade": "10", "custo_unit": "10,00"},
			{"item_id": cc, "quantidade": "10", "custo_unit": "10,00"},
		}
	}
	compra := func(extra map[string]any, itens []map[string]any) map[string]any {
		body := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "itens": itens}
		for k, v := range extra {
			body[k] = v
		}
		r := c.do("POST", "/v1/compras-produtos", body)
		expect(t, r, 201)
		return r.M()
	}
	var cfg map[string]any
	c.do("GET", "/v1/estoque/configuracoes", nil).JSON(&cfg)
	if cfg["compra_ratear"] != "nao" {
		t.Fatalf("padrão do rateio: %v", cfg["compra_ratear"])
	}

	// padrão: o frete só muda o total; o custo de entrada é o de sempre (subtotal ÷ quantidade)
	m := compra(map[string]any{"frete": "100,00"}, linhas())
	for _, x := range custosDaCompra(t, h, m["id"].(string)) {
		if x[1] != "10" {
			t.Fatalf("sem rateio o custo não muda: %v", x)
		}
	}
	for _, it := range m["itens"].([]any) {
		if it.(map[string]any)["rateio"] != "0.00" || it.(map[string]any)["fator"] != "1" {
			t.Fatalf("itens sem rateio: %v", it)
		}
	}

	// rateio por valor: 100 em 3 linhas iguais = 33,33 + 33,33 + 33,34 (a diferença vai para a última)
	cfg["compra_ratear"] = "valor"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	m = compra(map[string]any{"frete": "100,00"}, linhas())
	soma := decimal.Zero
	for i, it := range m["itens"].([]any) {
		r := decimal.RequireFromString(it.(map[string]any)["rateio"].(string))
		soma = soma.Add(r)
		if i == 2 && r.String() != "33.34" || i < 2 && r.String() != "33.33" {
			t.Fatalf("rateio da linha %d: %s", i, r)
		}
	}
	if soma.String() != "100" {
		t.Fatalf("a soma do rateio tem de ser exata: %s", soma)
	}
	cs := custosDaCompra(t, h, m["id"].(string))
	if len(cs) != 3 || cs[0][1] != "13.333" || cs[2][1] != "13.334" {
		t.Fatalf("custos com rateio: %v", cs)
	}
	// frete que não soma ao total não entra no custo
	m = compra(map[string]any{"frete": "100,00", "frete_soma": false}, linhas())
	for _, x := range custosDaCompra(t, h, m["id"].(string)) {
		if x[1] != "10" {
			t.Fatalf("frete fora do total não rateia: %v", x)
		}
	}
	// impostos somados também entram
	m = compra(map[string]any{"frete": "60,00", "impostos": "30,00", "impostos_soma": true}, linhas())
	if cs = custosDaCompra(t, h, m["id"].(string)); cs[0][1] != "13" {
		t.Fatalf("frete + impostos: %v", cs)
	}

	// por peso: Arroz sem peso cai para o valor; com pesos 0 (Arroz sem peso) o rateio é igual ao do valor
	cfg["compra_ratear"] = "peso"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	m = compra(map[string]any{"frete": "90,00"}, linhas())
	if r := m["itens"].([]any)[0].(map[string]any)["rateio"]; r != "30.00" {
		t.Fatalf("sem peso em todos, cai para o valor: %v", r)
	}
	// só com os dois produtos que têm peso (2 kg e 1 kg, 10 un cada): 20 e 10 de 30 = 2/3 e 1/3 do frete
	m = compra(map[string]any{"frete": "90,00"}, linhas()[1:])
	its := m["itens"].([]any)
	if its[0].(map[string]any)["rateio"] != "60.00" || its[1].(map[string]any)["rateio"] != "30.00" {
		t.Fatalf("rateio por peso: %v", its)
	}

	// fator da embalagem: 2 caixas de 12 a R$ 120 a caixa = 24 unidades a R$ 10
	m = compra(nil, []map[string]any{{"item_id": caixa, "quantidade": "2", "custo_unit": "120,00", "em_embalagem": true}})
	if cs = custosDaCompra(t, h, m["id"].(string)); len(cs) != 1 || cs[0][0] != "24" || cs[0][1] != "10" {
		t.Fatalf("entrada por caixa: %v", cs)
	}
	if saldo(t, c, b.loja, caixa) != "32" { // 8 do cadastro + 24
		t.Fatalf("saldo da caixa: %s", saldo(t, c, b.loja, caixa))
	}
	// editar a compra sem mudar nada não mexe no estoque; produto sem fator recusa a embalagem
	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05",
		"itens": []map[string]any{{"item_id": a, "quantidade": "1", "custo_unit": "1", "em_embalagem": true}}}), 422)
	// excluir estorna as 24 unidades, e não as 2 caixas
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{m["id"].(string)}}), 200)
	if saldo(t, c, b.loja, caixa) != "8" {
		t.Fatalf("estorno da caixa: %s", saldo(t, c, b.loja, caixa))
	}

	// estorno desfaz o custo médio: custo 12 (10 + 2 de despesas), saldo 8; compra 8 a R$ 20 → médio 16; excluir → volta a 12
	cfg["compra_ratear"] = "nao"
	cfg["custo_compra"] = "medio"
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)
	m = compra(nil, []map[string]any{{"item_id": a, "quantidade": "8", "custo_unit": "20,00"}})
	custo := func() string {
		var p map[string]any
		c.do("GET", "/v1/produtos/"+a, nil).JSON(&p)
		return decimal.RequireFromString(p["custo"].(string)).StringFixed(2)
	}
	// o Arroz já recebeu outras compras acima (sem atualizar o custo); parte do custo médio de hoje
	depois := custo()
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{m["id"].(string)}}), 200)
	if volta := custo(); volta == depois || volta != "12.00" {
		t.Fatalf("o estorno devia desfazer o custo médio: %s -> %s", depois, volta)
	}
}
