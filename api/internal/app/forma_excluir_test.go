package app_test

import (
	"context"
	"slices"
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

// A conferência da única forma vale com pedidos ao mesmo tempo: duas exclusões, e uma exclusão com as regras do funcionário
// sendo salvas. Cada corrida segura a linha em disputa, põe os pedidos na fila e solta; nenhum pode acabar em deadlock (500).
func TestExcluirFormaAoMesmoTempo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Excluir Junto")
	const financeiro, vendas = "/v1/financeiro/formas-pagamento/", "/v1/formas-pagamento/"
	forma := formasPorTipo(t, c)
	loja := meDe(t, c)["loja_atual"].(map[string]any)["id"].(string)
	funcionario := func(nome string) (id, regras string) {
		t.Helper()
		r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "lojas": []string{loja}, "acesso": map[string]any{"permitir": false}})
		expect(t, r, 201)
		id = r.M()["id"].(string)
		return id, "/v1/funcionarios/" + id + "/regras-venda"
	}
	salvar := func(regras string, ids ...string) resp {
		return c.do("PUT", regras, map[string]any{"preco_travado": false, "formas": ids, "tabelas": []string{}})
	}
	permitidas := func(regras string) []any {
		t.Helper()
		r := c.do("GET", regras, nil)
		expect(t, r, 200)
		return r.M()["formas"].([]any)
	}
	const travaRegra = `SELECT 1 FROM funcionario_regras_venda WHERE funcionario_id = $1 FOR UPDATE`
	const travaForma = `SELECT 1 FROM formas_pagamento WHERE id = $1 FOR UPDATE`

	// duas exclusões de um funcionário com duas formas: só uma passa
	ana, regrasAna := funcionario("Ana Duas Formas")
	expect(t, salvar(regrasAna, forma["pix"], forma["cartao_debito"]), 200)
	rs := corridaDeTravas(t, h, "a regra do funcionário", "funcionario_regras_venda", travaRegra, []any{ana},
		func() resp { return c.do("DELETE", financeiro+forma["pix"], nil) },
		func() resp { return c.do("DELETE", vendas+forma["cartao_debito"], nil) })
	status := []int{rs[0].Status, rs[1].Status}
	slices.Sort(status)
	if !slices.Equal(status, []int{204, 409}) || len(permitidas(regrasAna)) != 1 {
		t.Fatalf("duas exclusões: %d %s / %d %s", rs[0].Status, rs[0].Body, rs[1].Status, rs[1].Body)
	}

	// salvar as regras enquanto se exclui uma forma que sai delas: os dois passam
	bia, regrasBia := funcionario("Bia Troca Formas")
	expect(t, salvar(regrasBia, forma["cartao_credito"], forma["cheque"]), 200)
	rs = corridaDeTravas(t, h, "a regra do funcionário", "funcionario_regras_venda", travaRegra, []any{bia},
		func() resp { return salvar(regrasBia, forma["cheque"]) },
		func() resp { return c.do("DELETE", financeiro+forma["cartao_credito"], nil) })
	expect(t, rs[0], 200)
	expect(t, rs[1], 204)

	// a forma passa a ser a única de alguém antes de a exclusão olhar: recusada
	_, regrasCid := funcionario("Cid Forma Nova")
	rs = corridaDeTravas(t, h, "a forma", "forma", travaForma, []any{forma["dinheiro"]},
		func() resp { return salvar(regrasCid, forma["dinheiro"]) },
		func() resp { return c.do("DELETE", financeiro+forma["dinheiro"], nil) })
	expect(t, rs[0], 200)
	expect(t, rs[1], 409)
	if !strings.Contains(string(rs[1].Body), "única forma de pagamento permitida") || len(permitidas(regrasCid)) != 1 {
		t.Fatalf("exclusão depois da regra: %s", rs[1].Body)
	}

	// a exclusão chega antes: salvar com a forma que sumiu é erro no campo, não lista vazia
	_, regrasDani := funcionario("Dani Forma Sumida")
	rs = corridaDeTravas(t, h, "a forma", "forma", travaForma, []any{forma["boleto"]},
		func() resp { return c.do("DELETE", vendas+forma["boleto"], nil) },
		func() resp { return salvar(regrasDani, forma["boleto"]) })
	expect(t, rs[0], 204)
	expect(t, rs[1], 422)
}
