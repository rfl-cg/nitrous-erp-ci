package app_test

import (
	"strings"
	"testing"
)

// CEL-06: «Valor mínimo» e «Valor máximo» do filtro de vendas e orçamentos. O total, a soma e o resumo por situação seguem
// o mesmo filtro, e o valor ilegível é recusado (nunca descartado).
func TestPedidosFiltroPorValor(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Filtro por Valor")
	x := montarVendas(t, c)
	// arroz no Varejo: 15,60 a unidade → 15,60, 31,20 e 46,80
	for _, q := range []string{"1", "2", "3"} {
		expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": q}}}), 201)
	}
	type pagina struct {
		Total     int
		Soma      string
		Situacoes []struct{ Quantidade int }
	}
	for _, caso := range []struct {
		query string
		total int
		soma  string
	}{
		{"", 3, "93.60"},
		{"valor_de=31.20", 2, "78.00"},
		{"valor_ate=31,20", 2, "46.80"},
		{"valor_de=16&valor_ate=40", 1, "31.20"},
		{"valor_de=1000", 0, "0.00"},
	} {
		var p pagina
		r := c.do("GET", "/v1/orcamentos?"+caso.query, nil)
		expect(t, r, 200)
		r.JSON(&p)
		resumo := 0
		for _, s := range p.Situacoes {
			resumo += s.Quantidade
		}
		if p.Total != caso.total || p.Soma != caso.soma || resumo != caso.total {
			t.Errorf("?%s: total %d, soma %s, resumo %d; esperava %d e %s", caso.query, p.Total, p.Soma, resumo, caso.total, caso.soma)
		}
	}
	for _, campo := range []string{"valor_de", "valor_ate"} {
		r := c.do("GET", "/v1/vendas?"+campo+"=abc", nil)
		if r.Status != 422 || !strings.Contains(string(r.Body), campo) {
			t.Errorf("%s ilegível: esperava 422 no campo, veio %d: %s", campo, r.Status, r.Body)
		}
	}
	out, err := chamarMCP(h.sessaoMCP(t, c), "listar_orcamentos", map[string]any{"valor_de": "16", "valor_ate": "40"})
	if lista, _ := out.(map[string]any); err != nil || lista["total"] != float64(1) || lista["soma"] != "31.20" {
		t.Errorf("MCP difere do HTTP: %v %v", out, err)
	}
}
