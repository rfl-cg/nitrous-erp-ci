package app_test

import (
	"testing"
	"time"
)

// GAR-01: o orçamento que vira venda ganha a garantia; salvar de novo e reordenar as linhas não a troca; voltar a orçamento a limpa.
func TestGarantiaGerarVendaEReordenar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Garantia Gerar")
	x := montarVendas(t, c)
	b := x.b
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", map[string]any{"garantia_meses": 12})), 200)
	expect(t, c.do("PUT", "/v1/produtos/"+x.copo, produto(b, "Copo", map[string]any{"garantia_meses": 6})), 200)
	garantias := func(rota, id string) []string {
		var p map[string]any
		c.do("GET", "/v1/"+rota+"/"+id, nil).JSON(&p)
		out := []string{}
		for _, it := range p["itens"].([]any) {
			g, _ := it.(map[string]any)["garantia_ate"].(string)
			out = append(out, g)
		}
		return out
	}

	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-01", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}, {"item_id": x.copo, "quantidade": "1"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if g := garantias("orcamentos", id); g[0] != "" || g[1] != "" {
		t.Fatalf("orçamento sem garantia: %v", g)
	}
	// «Em andamento» não lança estoque nem financeiro: a venda segue editável (a concretizada trava os itens e não deixa reordenar)
	r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"situacao_id": x.sitVen["Em andamento"]})
	expect(t, r, 200)
	dv := r.M()["data_venda"].(string)
	venda, _ := time.Parse("2006-01-02", dv)
	g := garantias("vendas", id)
	if g[0] != venda.AddDate(1, 0, 0).Format("2006-01-02") || g[1] == "" {
		t.Fatalf("garantia ao gerar a venda: %v (venda %s)", g, dv)
	}

	// salvar de novo, com o prazo do item mudado e as linhas em outra ordem: cada linha guarda a sua
	expect(t, c.do("PUT", "/v1/produtos/"+x.arroz, produto(b, "Arroz 5 kg", map[string]any{"garantia_meses": 24})), 200)
	expect(t, c.do("PUT", "/v1/produtos/"+x.copo, produto(b, "Copo", map[string]any{"garantia_meses": 1})), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+id, map[string]any{"cliente_id": x.cliente, "data": dv, "itens": []map[string]any{{"item_id": x.copo, "quantidade": "1"}, {"item_id": x.arroz, "quantidade": "1"}}}), 200)
	g2 := garantias("vendas", id)
	if g2[0] != g[1] || g2[1] != g[0] {
		t.Fatalf("reordenar trocou a garantia: antes %v, depois %v", g, g2)
	}

	// excluir a venda de um orçamento convertido o devolve a orçamento sem garantia
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{id}}), 200)
	for _, v := range garantias("orcamentos", id) {
		if v != "" {
			t.Fatalf("orçamento restaurado ainda com garantia: %q", v)
		}
	}
}
