package app_test

import (
	"testing"
)

// ROB-19: Idempotency-Key nas rotas que mexem em saldo (baixa, baixa em lote, transferência entre contas, lançamento novo, ajuste de
// estoque, transferência entre lojas e devolução de compra). Mesma chave e mesmo corpo: a resposta original, um efeito só; chave nova:
// efeito novo; corpo diferente: 422; sem a chave: como antes.
func TestIdempotenciaFinanceiroROB19(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Idem Financeiro")
	tid := tenantDe(t, h, email)
	b := montarFin(t, c)
	lancs := func() int {
		return contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1`, tid)
	}
	baixas := func(id string) int {
		return contar(t, h, `SELECT count(*) FROM lancamento_baixas WHERE tenant_id = $1 AND lancamento_id = $2 AND estornada_em IS NULL`, tid, id)
	}

	// lançamento novo: a repetição não cria outro
	corpo := b.pagar(map[string]any{"descricao": "Aluguel idem", "valor": "100,00"})
	r1 := c.doChave("POST", "/v1/financeiro/contas-a-pagar", "lanc-0001", corpo)
	expect(t, r1, 201)
	antes := lancs()
	r2 := c.doChave("POST", "/v1/financeiro/contas-a-pagar", "lanc-0001", corpo)
	expect(t, r2, 201)
	if r2.Header.Get("Idempotent-Replayed") != "true" || r2.M()["id"] != r1.M()["id"] || lancs() != antes {
		t.Fatalf("repetição criou de novo: %s | %d != %d", r2.Body, lancs(), antes)
	}
	outro := b.pagar(map[string]any{"descricao": "Aluguel idem", "valor": "101,00"})
	expect(t, c.doChave("POST", "/v1/financeiro/contas-a-pagar", "lanc-0001", outro), 422)
	id := r1.M()["id"].(string)

	// baixa parcial: a mesma chave baixa uma vez só; chave nova baixa de novo; o mesmo corpo em outro lançamento não vira a mesma baixa
	baixa := map[string]any{"data": "2026-11-08", "valor": "10,00"}
	caminho := "/v1/financeiro/contas-a-pagar/" + id + "/baixas"
	b1 := c.doChave("POST", caminho, "baixa-0001", baixa)
	expect(t, b1, 200)
	b2 := c.doChave("POST", caminho, "baixa-0001", baixa)
	expect(t, b2, 200)
	if b2.Header.Get("Idempotent-Replayed") != "true" || baixas(id) != 1 || b2.M()["saldo"] != b1.M()["saldo"] || b1.M()["saldo"] == nil || b2.M()["id"] != b1.M()["id"] {
		t.Fatalf("repetição baixou de novo: %d baixas | %s", baixas(id), b2.Body)
	}
	expect(t, c.doChave("POST", caminho, "baixa-0001", map[string]any{"data": "2026-11-08", "valor": "11,00"}), 422)
	expect(t, c.doChave("POST", caminho, "baixa-0002", baixa), 200)
	if baixas(id) != 2 {
		t.Fatalf("chave nova não baixou: %d", baixas(id))
	}
	expect(t, c.do("POST", caminho, baixa), 200) // sem chave: como antes
	if baixas(id) != 3 {
		t.Fatalf("sem chave não baixou: %d", baixas(id))
	}
	rOutro := c.doChave("POST", "/v1/financeiro/contas-a-pagar", "lanc-0002", b.pagar(map[string]any{"descricao": "Outra", "valor": "100,00"}))
	expect(t, rOutro, 201)
	idOutro := rOutro.M()["id"].(string)
	expect(t, c.doChave("POST", "/v1/financeiro/contas-a-pagar/"+idOutro+"/baixas", "baixa-0001", baixa), 422) // outro id no caminho: não é a mesma baixa
	if baixas(idOutro) != 0 {
		t.Fatal("a chave de outro lançamento baixou este")
	}

	// baixa em lote
	var ids []string
	for _, n := range []string{"L1", "L2"} {
		r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(map[string]any{"descricao": n, "valor": "30,00"}))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	lote := map[string]any{"ids": ids, "data": "2026-11-08"}
	l1 := c.doChave("POST", "/v1/financeiro/contas-a-pagar/baixar-lote", "lote-0001", lote)
	expect(t, l1, 200)
	l2 := c.doChave("POST", "/v1/financeiro/contas-a-pagar/baixar-lote", "lote-0001", lote)
	expect(t, l2, 200)
	if l1.M()["baixados"].(float64) != 2 || l2.Header.Get("Idempotent-Replayed") != "true" || l2.M()["baixados"].(float64) != 2 || baixas(ids[0]) != 1 || baixas(ids[1]) != 1 {
		t.Fatalf("lote: %s | %s", l1.Body, l2.Body)
	}

	// transferência entre contas: um par de lançamentos, o saldo mexe uma vez
	saldo0 := contaSaldo(t, c, b.conta)
	tr := map[string]any{"conta_origem_id": b.conta, "conta_destino_id": b.conta2, "valor": "50,00", "forma_pagamento_id": b.din, "vencimento": "2026-11-08", "competencia": "2026-11-08"}
	t1 := c.doChave("POST", "/v1/financeiro/transferencias", "transf-0001", tr)
	expect(t, t1, 201)
	apos := contaSaldo(t, c, b.conta)
	t2 := c.doChave("POST", "/v1/financeiro/transferencias", "transf-0001", tr)
	expect(t, t2, 201)
	if t2.Header.Get("Idempotent-Replayed") != "true" || t2.M()["id"] != t1.M()["id"] || contaSaldo(t, c, b.conta) != apos || apos == saldo0 {
		t.Fatalf("transferência repetida mexeu no saldo: %s -> %s -> %s", saldo0, apos, contaSaldo(t, c, b.conta))
	}
	tr2 := map[string]any{"conta_origem_id": b.conta, "conta_destino_id": b.conta2, "valor": "51,00", "forma_pagamento_id": b.din, "vencimento": "2026-11-08", "competencia": "2026-11-08"}
	expect(t, c.doChave("POST", "/v1/financeiro/transferencias", "transf-0001", tr2), 422)
	expect(t, c.doChave("POST", "/v1/financeiro/transferencias", "transf-0002", tr), 201)
	if contaSaldo(t, c, b.conta) == apos {
		t.Fatal("chave nova não transferiu")
	}
}

func TestIdempotenciaEstoqueROB19(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Idem Estoque")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Shopping"})
	expect(t, r, 201)
	shopping := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Detergente", nil)) // saldo 8
	expect(t, r, 201)
	det := r.M()["id"].(string)
	itens := []map[string]any{{"item_id": det, "quantidade": "2"}}

	// ajuste: a repetição não mexe no saldo de novo
	aj := map[string]any{"tipo": "saida", "itens": itens}
	a1 := c.doChave("POST", "/v1/ajustes-estoque", "aj-0001", aj)
	expect(t, a1, 201)
	a2 := c.doChave("POST", "/v1/ajustes-estoque", "aj-0001", aj)
	expect(t, a2, 201)
	if a2.Header.Get("Idempotent-Replayed") != "true" || a2.M()["id"] != a1.M()["id"] || saldo(t, c, b.loja, det) != "6" {
		t.Fatalf("ajuste repetido: %s | saldo %s", a2.Body, saldo(t, c, b.loja, det))
	}
	expect(t, c.doChave("POST", "/v1/ajustes-estoque", "aj-0001", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": det, "quantidade": "3"}}}), 422)
	expect(t, c.doChave("POST", "/v1/ajustes-estoque", "aj-0002", aj), 201)
	if saldo(t, c, b.loja, det) != "4" {
		t.Fatalf("chave nova: saldo %s", saldo(t, c, b.loja, det))
	}
	expect(t, c.do("POST", "/v1/ajustes-estoque", aj), 201) // sem chave: como antes
	if saldo(t, c, b.loja, det) != "2" {
		t.Fatalf("sem chave: saldo %s", saldo(t, c, b.loja, det))
	}

	// transferência entre lojas
	tf := map[string]any{"loja_origem_id": b.loja, "loja_destino_id": shopping, "itens": []map[string]any{{"item_id": det, "quantidade": "1"}}}
	f1 := c.doChave("POST", "/v1/transferencias", "tf-0001", tf)
	expect(t, f1, 201)
	f2 := c.doChave("POST", "/v1/transferencias", "tf-0001", tf)
	expect(t, f2, 201)
	if f2.Header.Get("Idempotent-Replayed") != "true" || f2.M()["id"] != f1.M()["id"] || saldo(t, c, b.loja, det) != "1" {
		t.Fatalf("transferência repetida: %s | saldo %s", f2.Body, saldo(t, c, b.loja, det))
	}
	expect(t, c.doChave("POST", "/v1/transferencias", "tf-0001", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": shopping, "itens": itens}), 422)
}

func TestIdempotenciaDevolucaoCompraROB19(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Loja Idem Devolucao")
	compra := x.comprar(t, x.confirm)
	outra := x.comprar(t, x.confirm)
	corpo := map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}}
	caminho := "/v1/compras-produtos/" + compra + "/devolucoes"
	quanto := func() int {
		var l []map[string]any
		x.c.do("GET", caminho, nil).JSON(&l)
		return len(l)
	}
	d1 := x.c.doChave("POST", caminho, "dev-0001", corpo)
	expect(t, d1, 201)
	d2 := x.c.doChave("POST", caminho, "dev-0001", corpo)
	expect(t, d2, 201)
	if d2.Header.Get("Idempotent-Replayed") != "true" || d2.M()["id"] != d1.M()["id"] || quanto() != 1 {
		t.Fatalf("devolução repetida: %s | %d", d2.Body, quanto())
	}
	expect(t, x.c.doChave("POST", caminho, "dev-0001", map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "3"}}}), 422)
	expect(t, x.c.doChave("POST", "/v1/compras-produtos/"+outra+"/devolucoes", "dev-0001", corpo), 422) // outra compra: outro pedido
	expect(t, x.c.doChave("POST", caminho, "dev-0002", corpo), 201)
	if quanto() != 2 {
		t.Fatalf("chave nova: %d devoluções", quanto())
	}
}
