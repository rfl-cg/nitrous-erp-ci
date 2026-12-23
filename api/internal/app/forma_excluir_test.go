package app_test

import (
	"context"
	"strings"
	"testing"
)

// Excluir forma de pagamento (Vendas e Financeiro): a configuração de boleto não some junto, e a única forma permitida a um
// funcionário não pode ser excluída (lista vazia libera todas).
func TestExcluirFormaGuardaBoletoERegraDoFuncionario(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Excluir Forma")
	b := montarFin(t, c)
	const financeiro, vendas = "/v1/financeiro/formas-pagamento/", "/v1/formas-pagamento/"

	expect(t, c.do("PUT", financeiro+b.boleto+"/boleto", configBB(b.conta2)), 200)
	for _, rota := range []string{financeiro, vendas} {
		expect(t, c.do("DELETE", rota+b.boleto, nil), 409)
	}
	var configs int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM boleto_configuracoes WHERE forma_pagamento_id = $1`, b.boleto).Scan(&configs); err != nil || configs != 1 {
		t.Fatalf("configuração de boleto: %d %v", configs, err)
	}

	pix := formasPorTipo(t, c)["pix"]
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Rita Uma Forma", "lojas": []string{meDe(t, c)["loja_atual"].(map[string]any)["id"].(string)},
		"acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	regras := "/v1/funcionarios/" + r.M()["id"].(string) + "/regras-venda"
	permitidas := func(ids ...string) {
		t.Helper()
		expect(t, c.do("PUT", regras, map[string]any{"preco_travado": false, "formas": ids, "tabelas": []string{}}), 200)
	}
	recusaUnica := func(id string) {
		t.Helper()
		for _, rota := range []string{financeiro, vendas} {
			r := c.do("DELETE", rota+id, nil)
			expect(t, r, 409)
			if !strings.Contains(string(r.Body), "única forma de pagamento permitida") {
				t.Fatalf("%s: %s", rota, r.Body)
			}
		}
	}
	permitidas(pix)
	recusaUnica(pix)

	// com duas, excluir uma só estreita a lista; a que sobra volta a ser a única
	permitidas(pix, b.din)
	expect(t, c.do("DELETE", financeiro+pix, nil), 204)
	recusaUnica(b.din)
	r = c.do("GET", regras, nil)
	expect(t, r, 200)
	if formas := r.M()["formas"].([]any); len(formas) != 1 || formas[0] != b.din {
		t.Fatalf("formas permitidas: %s", r.Body)
	}
}
