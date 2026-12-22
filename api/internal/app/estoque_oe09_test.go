package app_test

import (
	"strings"
	"testing"
)

// OE-09: perda e descarte com motivo: saída de estoque com origem própria, custo do produto na hora e relatório por motivo.
func TestPerdaDeEstoqueComMotivo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Perdas Estoque")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Leite", nil)) // saldo 8, custo final 12
	expect(t, r, 201)
	leite := r.M()["id"].(string)

	// motivos padrão semeados uma vez
	var ms []map[string]any
	c.do("GET", "/v1/motivos-perda-estoque", nil).JSON(&ms)
	if len(ms) != 5 || ms[0]["nome"] != "Quebra" {
		t.Fatalf("motivos padrão: %v", ms)
	}
	var quebra, vencimento string
	for _, m := range ms {
		switch m["nome"] {
		case "Quebra":
			quebra = m["id"].(string)
		case "Vencimento":
			vencimento = m["id"].(string)
		}
	}
	// lista própria: criar, renomear e duplicado
	r = c.do("POST", "/v1/motivos-perda-estoque", map[string]any{"nome": "Chuva"})
	expect(t, r, 201)
	chuva := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/motivos-perda-estoque", map[string]any{"nome": "Chuva"}), 422)
	expect(t, c.do("PUT", "/v1/motivos-perda-estoque/"+chuva, map[string]any{"nome": "Enchente"}), 200)
	expect(t, c.do("DELETE", "/v1/motivos-perda-estoque/"+chuva, nil), 204)

	// perda: baixa o estoque ao custo do produto, com motivo
	perda := func(motivo, qtd string) resp {
		return c.do("POST", "/v1/ajustes-estoque/perdas", map[string]any{"motivo_id": motivo, "observacoes": "Caixa caiu", "itens": []map[string]any{{"item_id": leite, "quantidade": qtd}}})
	}
	r = perda(quebra, "3")
	expect(t, r, 201)
	a := r.M()
	if a["tipo"] != "saida" || a["motivo_perda"] != "Quebra" || a["total"] != "36.00" {
		t.Fatalf("perda: %v", a)
	}
	if saldo(t, c, b.loja, leite) != "5" {
		t.Fatalf("saldo depois da perda: %s", saldo(t, c, b.loja, leite))
	}
	var origem, custo string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT origem, custo_unit::text FROM estoque_movimentos WHERE origem_id = $1`, a["id"]).Scan(&origem, &custo); err != nil || origem != "perda" || !strings.HasPrefix(custo, "12") {
		t.Fatalf("movimento da perda: %s %s %v", origem, custo, err)
	}
	expect(t, perda(vencimento, "1"), 201)
	expect(t, perda("00000000-0000-0000-0000-000000000001", "1"), 422) // motivo inexistente
	expect(t, perda(quebra, "0"), 422)
	expect(t, c.do("DELETE", "/v1/motivos-perda-estoque/"+quebra, nil), 409) // em uso

	// o ajuste comum continua como era (sem motivo) e não entra no relatório
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": leite, "quantidade": "1"}}}), 201)
	got := c.do("GET", "/v1/ajustes-estoque/"+a["id"].(string), nil).M()
	if got["motivo_perda"] != "Quebra" {
		t.Fatalf("detalhe do ajuste: %v", got["motivo_perda"])
	}

	// relatório de perdas por motivo
	rel := gerarRel(t, c, "/v1/relatorios/perdas-estoque?de=2020-01-01&ate=2099-12-31")
	m := rel.mapas()
	if len(m) != 2 {
		t.Fatalf("relatório de perdas: %v", m)
	}
	rel = gerarRel(t, c, "/v1/relatorios/perdas-estoque?de=2020-01-01&ate=2099-12-31&motivo_perda_estoque_id="+quebra)
	m = rel.mapas()
	if len(m) != 1 || m[0]["motivo"] != "Quebra" || m[0]["produto"] != "Leite" || m[0]["custo_total"] != "36.00" {
		t.Fatalf("relatório por motivo: %v", m)
	}

	// isolamento: outra empresa não vê os motivos nem as perdas
	o, _ := h.empresa("Perdas Estoque B")
	var mo []map[string]any
	o.do("GET", "/v1/motivos-perda-estoque", nil).JSON(&mo)
	for _, x := range mo {
		if x["id"] == quebra {
			t.Fatal("B viu o motivo da A")
		}
	}
	expect(t, o.do("POST", "/v1/ajustes-estoque/perdas", map[string]any{"motivo_id": quebra, "itens": []map[string]any{{"item_id": leite, "quantidade": "1"}}}), 422)
}
