package app_test

import (
	"fmt"
	"testing"
)

// GAR-01: prazo de garantia no item, gravado na venda, consulta «Garantia» e o isolamento entre empresas.
func TestGarantiaDoProduto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Garantia Loja")
	x := montarVendas(t, c)
	b := x.b

	// a ficha guarda o prazo; omitir não apaga; fora de 0 a 120 recusa
	var prod map[string]any
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", map[string]any{"garantia_meses": 1, "garantia_fornecedor_meses": 24})), 200)
	c.do("GET", "/v1/produtos/"+x.arroz, nil).JSON(&prod)
	if prod["garantia_meses"] != float64(1) || prod["garantia_fornecedor_meses"] != float64(24) {
		t.Fatalf("garantia da ficha: %v %v", prod["garantia_meses"], prod["garantia_fornecedor_meses"])
	}
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", nil)), 200)
	c.do("GET", "/v1/produtos/"+x.arroz, nil).JSON(&prod)
	if prod["garantia_meses"] != float64(1) {
		t.Fatalf("omitir não pode apagar a garantia: %v", prod["garantia_meses"])
	}
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", map[string]any{"garantia_meses": 130})), 422)

	linhas := func(itens ...map[string]any) map[string]any {
		// venda no passado (31/01/2026): a garantia de 1 mês já venceu na consulta abaixo
		return map[string]any{"cliente_id": x.cliente, "data": "2026-01-31", "itens": itens}
	}
	venda := func(corpo map[string]any) map[string]any {
		r := c.do("POST", "/v1/vendas", corpo)
		expect(t, r, 201)
		return r.M()
	}
	garantiaDe := func(v map[string]any, i int) string {
		var p map[string]any
		c.do("GET", "/v1/vendas/"+v["id"].(string), nil).JSON(&p)
		g, _ := p["itens"].([]any)[i].(map[string]any)["garantia_ate"].(string)
		return g
	}

	// fim de mês: 31/01 + 1 mês = 28/02; item sem garantia (copo) não ganha data
	v := venda(linhas(map[string]any{"item_id": x.arroz, "quantidade": "2"}, map[string]any{"item_id": x.copo, "quantidade": "1"}))
	if g := garantiaDe(v, 0); g != "2026-02-28" {
		t.Fatalf("31/01 + 1 mês: %q", g)
	}
	if g := garantiaDe(v, 1); g != "" {
		t.Fatalf("item sem garantia: %q", g)
	}

	// orçamento não grava garantia
	r := c.do("POST", "/v1/orcamentos", linhas(map[string]any{"item_id": x.arroz, "quantidade": "1"}))
	expect(t, r, 201)
	var orc map[string]any
	c.do("GET", "/v1/orcamentos/"+r.M()["id"].(string), nil).JSON(&orc)
	if g, _ := orc["itens"].([]any)[0].(map[string]any)["garantia_ate"].(string); g != "" {
		t.Fatalf("orçamento sem garantia gravada: %q", g)
	}

	// mudar o prazo do item não muda a venda antiga, nem ao salvar a venda de novo com as mesmas linhas
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", map[string]any{"garantia_meses": 12})), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+v["id"].(string), linhas(map[string]any{"item_id": x.arroz, "quantidade": "2"}, map[string]any{"item_id": x.copo, "quantidade": "1"})), 200)
	if g := garantiaDe(v, 0); g != "2026-02-28" {
		t.Fatalf("venda antiga mudou com o item: %q", g)
	}
	// uma venda nova já usa o prazo novo
	v2 := venda(linhas(map[string]any{"item_id": x.arroz, "quantidade": "3"}))
	if g := garantiaDe(v2, 0); g != "2027-01-31" {
		t.Fatalf("12 meses: %q", g)
	}

	// devolução parcial não apaga a garantia da linha
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v2["id"], "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	if g := garantiaDe(v2, 0); g != "2027-01-31" {
		t.Fatalf("devolução parcial: %q", g)
	}

	// consulta por cliente (CPF/CNPJ com máscara, nome) e por número da venda
	var pg struct {
		Total int              `json:"total"`
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/garantias?q=11.222.333/0001-81", nil).JSON(&pg)
	if pg.Total != 3 {
		t.Fatalf("por documento: %d", pg.Total)
	}
	c.do("GET", "/v1/garantias?q=Serra", nil).JSON(&pg)
	if pg.Total != 3 {
		t.Fatalf("por nome: %d", pg.Total)
	}
	c.do("GET", fmt.Sprintf("/v1/garantias?numero=%v", v["numero_venda"]), nil).JSON(&pg)
	if pg.Total != 2 {
		t.Fatalf("por número: %d", pg.Total)
	}
	sit := map[string]string{}
	for _, l := range pg.Items {
		sit[l["nome"].(string)] = l["situacao"].(string)
	}
	if sit["Arroz 5 kg"] != "vencida" || sit["Copo"] != "sem_garantia" {
		t.Fatalf("situações: %v", sit)
	}

	// uma venda de hoje com 12 meses está em garantia e pode abrir a devolução
	hoje := venda(map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	c.do("GET", fmt.Sprintf("/v1/garantias?numero=%v", hoje["numero_venda"]), nil).JSON(&pg)
	if len(pg.Items) != 1 || pg.Items[0]["situacao"] != "em_garantia" || pg.Items[0]["pode_devolver"] != true {
		t.Fatalf("em garantia: %v", pg.Items)
	}
	// sem filtro: erro de validação
	expect(t, c.do("GET", "/v1/garantias", nil), 422)

	// outra empresa não enxerga nada, nem pelo mesmo documento
	c2, _ := h.empresa("Garantia Outra")
	montarVendas(t, c2)
	c2.do("GET", "/v1/garantias?q=11222333000181", nil).JSON(&pg)
	if pg.Total != 0 {
		t.Fatalf("isolamento: %d", pg.Total)
	}
}
