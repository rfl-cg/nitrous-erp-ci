package app_test

import (
	"strings"
	"testing"
)

// financeiro-55 (referência 04 §2.2): plano de contas opcional em cada parcela da venda; vazio = «Vendas de produtos».
func TestVendaPlanoDeContasPorParcela(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Plano Parcela")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	var padrao, outra, outraNome, despesa string
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		if p["nivel"].(float64) != 3 || p["ativo"] != true {
			continue
		}
		switch {
		case p["codigo"] == "2.1.1":
			padrao = p["id"].(string)
		case p["movimentacao"] == "recebimento" && outra == "":
			outra, outraNome = p["id"].(string), p["codigo"].(string)+" - "+p["nome"].(string)
		case p["movimentacao"] == "pagamento":
			despesa = p["id"].(string)
		}
	}
	venc1, venc2 := diaRelogio(10), diaRelogio(40)
	parcelas := func(a, b any) []map[string]any {
		out := []map[string]any{{"vencimento": venc1, "valor": "15,60", "forma_id": forma["boleto"]}, {"vencimento": venc2, "valor": "15,60", "forma_id": forma["pix"]}}
		if a != nil {
			out[0]["plano_conta_id"] = a
		}
		if b != nil {
			out[1]["plano_conta_id"] = b
		}
		return out
	}
	venda := func(a, b any) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}, "condicao": "parcelado", "parcelas": parcelas(a, b)}
	}
	planos := func(id string) [2]string {
		t.Helper()
		cs := contasDaOrigem(t, c, "receber", "venda", id)
		if len(cs) != 2 {
			t.Fatalf("contas da venda: %v", cs)
		}
		var out [2]string
		for i, x := range cs {
			d := c.do("GET", "/v1/financeiro/contas-a-receber/"+x["id"].(string), nil)
			expect(t, d, 200)
			out[i] = d.M()["plano_conta_id"].(string)
		}
		return out
	}

	// conta de pagamento ou de outra empresa não serve
	for _, ruim := range []string{despesa} {
		r := c.do("POST", "/v1/vendas", venda(ruim, nil))
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "parcelas.0.plano_conta_id") {
			t.Fatalf("plano errado: %s", r.Body)
		}
	}
	outraEmpresa, _ := h.empresa("Loja Plano Parcela B")
	bb := montarFin(t, outraEmpresa)
	expect(t, c.do("POST", "/v1/vendas", venda(bb.receita, nil)), 422)

	r := c.do("POST", "/v1/vendas", venda(nil, outra))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	ps := r.M()["parcelas"].([]any)
	if _, tem := ps[0].(map[string]any)["plano_conta_id"]; tem || ps[1].(map[string]any)["plano_conta_id"] != outra || ps[1].(map[string]any)["plano_conta_nome"] != outraNome {
		t.Fatalf("parcelas: %v", ps)
	}
	if got := planos(id); got != [2]string{padrao, outra} {
		t.Fatalf("planos das contas: %v", got)
	}
	// a conta do plano usada numa parcela não se exclui
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		if p["id"] == outra && p["em_uso"].(float64) < 2 {
			t.Fatalf("em uso: %v", p["em_uso"])
		}
	}

	// a venda concretizada trava o pagamento; reaberta, editada e concretizada de novo, o financeiro nasce com as contas novas
	numero := contasDaOrigem(t, c, "receber", "venda", id)[0]["numero"]
	expect(t, c.do("PUT", "/v1/vendas/"+id, venda(nil, outra)), 200)
	if contasDaOrigem(t, c, "receber", "venda", id)[0]["numero"] != numero {
		t.Fatal("edição sem mudança não refaz os lançamentos")
	}
	reeditar := func(a, b any) {
		t.Helper()
		situacao := func(nome string) {
			t.Helper()
			expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen[nome]}), 200)
		}
		situacao("Em aberto")
		corpo := venda(a, b)
		corpo["situacao_id"] = x.sitVen["Em aberto"]
		expect(t, c.do("PUT", "/v1/vendas/"+id, corpo), 200)
		situacao("Concretizada")
	}
	reeditar(outra, outra)
	if got := planos(id); got != [2]string{outra, outra} {
		t.Fatalf("troca: %v", got)
	}
	reeditar(outra, nil)
	if got := planos(id); got != [2]string{outra, padrao} {
		t.Fatalf("volta ao padrão: %v", got)
	}

	// orçamento leva a escolha para a venda gerada
	orc := venda(outra, nil)
	delete(orc, "situacao_id")
	o := c.do("POST", "/v1/orcamentos", orc)
	expect(t, o, 201)
	g := c.do("POST", "/v1/orcamentos/"+o.M()["id"].(string)+"/gerar-venda", map[string]any{"situacao_id": x.sitVen["Concretizada"]})
	expect(t, g, 200)
	if got := planos(o.M()["id"].(string)); got != [2]string{outra, padrao} {
		t.Fatalf("venda do orçamento: %v", got)
	}
}
