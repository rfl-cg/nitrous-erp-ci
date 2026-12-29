package app_test

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
)

// YT-12: toda compra e toda venda (e o que nasce delas: devolução, estorno, cancelamento) lança no Financeiro SEMPRE com plano de
// contas, e a DRE do período fecha com os lançamentos. Os dois bugs que o vídeo mostrou ao vivo (compra fora da DRE por falta do plano
// padrão; transação aninhada) são esta mesma família: aqui provamos que não acontecem.

// planoDaOrigem é a conta do plano em que cada origem lança (a mesma de financeiro.planoDaOrigem e dos lançamentos de devolução).
var planoDaOrigemEsperado = map[string]string{"venda": "2.1.1", "compra": "1.2.2", "devolucao": "1.2.4", "devolucao_compra": "2.3.3"}

// todosOsLancamentos lê as duas listas do financeiro (a receber e a pagar) da empresa.
func todosOsLancamentos(t *testing.T, c *client) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, tipo := range []string{"receber", "pagar"} {
		var l struct {
			Items []map[string]any `json:"items"`
		}
		r := c.do("GET", "/v1/financeiro/contas-a-"+tipo+"?per_page=500", nil)
		expect(t, r, 200)
		r.JSON(&l)
		for _, it := range l.Items {
			it["_tipo"] = tipo
			out = append(out, it)
		}
	}
	return out
}

// conferePlanoDeTodos garante que nenhum lançamento fica sem plano de contas e que a conta é a esperada da origem. Devolve quantos
// lançamentos há por origem, para o teste provar que o fluxo realmente lançou.
func conferePlanoDeTodos(t *testing.T, c *client) map[string]int {
	t.Helper()
	porOrigem := map[string]int{}
	for _, l := range todosOsLancamentos(t, c) {
		origem, _ := l["origem"].(string)
		cod, _ := l["plano_conta_codigo"].(string)
		if cod == "" || l["plano_conta_nome"] == "" {
			t.Fatalf("lançamento sem plano de contas (origem %s): %v", origem, l)
		}
		if want, ok := planoDaOrigemEsperado[origem]; ok && cod != want {
			t.Fatalf("origem %s lançou no plano %s, esperava %s: %v", origem, cod, want, l)
		}
		porOrigem[origem]++
	}
	return porOrigem
}

// DRE do mês: o resultado pela competência é a soma dos lançamentos do mês (a receber menos a pagar) e nada fica «fora da DRE»,
// isto é, todo lançamento caiu numa categoria.
func confereDREFechaComFinanceiro(t *testing.T, c *client, mes string) {
	t.Helper()
	esperado := decimal.Zero
	n := 0
	for _, l := range todosOsLancamentos(t, c) {
		if l["status"] == "cancelado" || len(l["competencia"].(string)) < 7 || l["competencia"].(string)[:7] != mes {
			continue
		}
		v, _ := decimal.NewFromString(l["valor"].(string))
		if l["_tipo"] == "pagar" {
			v = v.Neg()
		}
		esperado = esperado.Add(v)
		n++
	}
	if n == 0 {
		t.Fatalf("nenhum lançamento com competência em %s", mes)
	}
	r := c.do("GET", "/v1/financeiro/dre?de="+mes+"&ate="+mes+"&buscar_por=competencia", nil)
	expect(t, r, 200)
	dre := r.M()
	if dre["fora_dre_total"] != "0.00" {
		t.Fatalf("lançamento caiu fora da DRE em %s (sem categoria): %v", mes, dre["fora_dre_total"])
	}
	if dre["resultado"] != esperado.StringFixed(2) {
		t.Fatalf("a DRE de %s não fecha com o financeiro: DRE %v, lançamentos %s (%d)", mes, dre["resultado"], esperado.StringFixed(2), n)
	}
}

func saldoTotalContas(t *testing.T, c *client) decimal.Decimal {
	t.Helper()
	var contas struct {
		SaldoTotal string `json:"saldo_total"`
	}
	r := c.do("GET", "/v1/financeiro/contas-bancarias", nil)
	expect(t, r, 200)
	r.JSON(&contas)
	v, _ := decimal.NewFromString(contas.SaldoTotal)
	return v
}

// O plano de contas do lançamento é obrigatório na própria tabela (a regra não depende só do código).
func TestLancamentoExigePlanoDeContasNoBanco(t *testing.T) {
	h := setup(t)
	var nulo string
	err := h.db.Sys.QueryRow(context.Background(), `SELECT is_nullable FROM information_schema.columns WHERE table_name = 'lancamentos' AND column_name = 'plano_conta_id'`).Scan(&nulo)
	if err != nil || nulo != "NO" {
		t.Fatalf("lancamentos.plano_conta_id precisa ser NOT NULL: %q %v", nulo, err)
	}
}

// Todos os fluxos de VENDA: à vista, parcelada, entrada na situação, cancelamento, devolução (estorno, vale e troca) e a venda paga com o vale.
func TestVendaSempreLancaComPlanoDeContasEADREFecha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Plano Vendas")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	antes := saldoTotalContas(t, c)

	venda := func(situacao string, qtd string, parcelas ...map[string]any) string {
		t.Helper()
		corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": situacao,
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}, "parcelas": parcelas}
		if len(parcelas) > 1 {
			corpo["condicao"] = "parcelado"
		}
		r := c.do("POST", "/v1/vendas", corpo)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	parc := func(venc, valor, f string) map[string]any {
		return map[string]any{"vencimento": venc, "valor": valor, "forma_id": forma[f]}
	}

	// à vista, em dinheiro (confirmada na hora), e a prazo em três parcelas
	vAvista := venda(x.sitVen["Concretizada"], "1", parc("2026-11-08", "15,60", "dinheiro"))
	vPrazo := venda(x.sitVen["Concretizada"], "3", parc("2026-12-10", "15,60", "boleto"), parc("2027-01-10", "15,60", "pix"), parc("2027-02-10", "15,60", "boleto"))
	if n := len(contasDaOrigem(t, c, "receber", "venda", vAvista)); n != 1 {
		t.Fatalf("à vista: %d lançamentos", n)
	}
	if n := len(contasDaOrigem(t, c, "receber", "venda", vPrazo)); n != 3 {
		t.Fatalf("a prazo: %d lançamentos", n)
	}
	// entrar na situação que lança depois de criada, sair (cancelar) e voltar: sempre com plano
	vSit := venda(x.sitVen["Em aberto"], "2", parc("2026-12-10", "31,20", "boleto"))
	expect(t, c.do("PUT", "/v1/vendas/"+vSit+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	conferePlanoDeTodos(t, c)
	expect(t, c.do("PUT", "/v1/vendas/"+vSit+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "venda", vSit)); n != 0 {
		t.Fatalf("cancelar estorna: %d", n)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+vSit+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	if n := len(contasDaOrigem(t, c, "receber", "venda", vSit)); n != 1 {
		t.Fatalf("voltou à situação: %d", n)
	}

	// devolução: parcial abate a parcela em aberto; o estorno em dinheiro de venda já recebida lança a saída em 1.2.4; a troca vira vale
	recebida := venda(x.sitVen["Concretizada"], "3", parc("2026-12-10", "46,80", "boleto"))
	cs := contasDaOrigem(t, c, "receber", "venda", recebida)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+cs[0]["id"].(string)+"/baixas", map[string]any{}), 200)
	expect(t, devolverItem(c, recebida, "1", "estorno"), 201)
	devVale := devolverItem(c, vPrazo, "1", "vale")
	expect(t, devVale, 201)
	r := c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": recebida, "tipo": "troca", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	expect(t, r, 201)
	vale := r.M()["vale_codigo"].(string)
	// a venda nova paga com o vale: a parcela do vale nasce confirmada e também com plano
	venda(x.sitVen["Concretizada"], "1", map[string]any{"vencimento": "2026-11-08", "valor": "15,60", "forma_id": forma["vale"], "vale_codigo": vale})

	por := conferePlanoDeTodos(t, c)
	for _, o := range []string{"venda", "devolucao"} {
		if por[o] == 0 {
			t.Fatalf("o fluxo não lançou nada da origem %s: %v", o, por)
		}
	}

	// excluir uma venda concretizada (sem baixa) leva os lançamentos embora, sem deixar lançamento solto
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{vSit}}), 200)
	conferePlanoDeTodos(t, c)

	confereDREFechaComFinanceiro(t, c, "2026-11")
	confereDREFechaComFinanceiro(t, c, relogioFixo(t).Format("2006-01")) // a devolução lança na data de hoje

	// pela data de movimentação: o que a DRE mostra no mês é o que as contas bancárias realmente mexeram
	r = c.do("GET", "/v1/financeiro/dre?de="+relogioFixo(t).Format("2006-01")+"&ate="+relogioFixo(t).Format("2006-01"), nil)
	expect(t, r, 200)
	dre := r.M()
	if dre["fora_dre_total"] != "0.00" {
		t.Fatalf("movimento fora da DRE: %v", dre["fora_dre_total"])
	}
	res, _ := decimal.NewFromString(dre["resultado"].(string))
	if mexeu := saldoTotalContas(t, c).Sub(antes); !mexeu.Equal(res) {
		t.Fatalf("o caixa mexeu %s e a DRE por movimentação mostra %s", mexeu, res)
	}
}

// Todos os fluxos de COMPRA: à vista, parcelada, sem parcelas explícitas, entrada na situação, cancelamento, recebimento parcial (não
// mexe no financeiro), devolução ao fornecedor (abate em aberto ou vira crédito 2.3.3).
func TestCompraSempreLancaComPlanoDeContasEADREFecha(t *testing.T) {
	h := setup(t)
	x := montarDevCompra(t, h, "Plano Compras")
	c := x.c
	antes := saldoTotalContas(t, c)

	// parcelada em duas
	prazo := x.comprar(t, x.confirm)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", prazo)); n != 2 {
		t.Fatalf("a prazo: %d lançamentos", n)
	}
	// à vista, sem parcelas informadas
	r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": x.forn, "data_emissao": "2026-11-06", "situacao_id": x.confirm, "forma_pagamento": "avista",
		"itens": []map[string]any{{"item_id": x.esponja, "quantidade": "2", "custo_unit": "5,00"}}})
	expect(t, r, 201)
	avista := r.M()["id"].(string)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", avista)); n != 1 {
		t.Fatalf("à vista: %d lançamentos", n)
	}
	// em aberto -> confirmada -> em aberto -> confirmada
	cancelavel := x.comprar(t, x.emAberto)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+cancelavel+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	conferePlanoDeTodos(t, c)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+cancelavel+"/situacao", map[string]any{"situacao_id": x.emAberto}), 200)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", cancelavel)); n != 0 {
		t.Fatalf("voltar estorna: %d", n)
	}
	expect(t, c.do("PUT", "/v1/compras-produtos/"+cancelavel+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	// recebimento parcial numa compra em aberto: o estoque entra e o financeiro continua sem lançamento
	recebida := x.comprar(t, x.emAberto)
	expect(t, receber(x, recebida, qtdRec(1, "4")), 201)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", recebida)); n != 0 {
		t.Fatalf("o recebimento não lança financeiro: %d", n)
	}
	// ... e quando a compra passa a lançar (depois de chegar tudo), os lançamentos nascem com plano
	expect(t, c.do("POST", "/v1/compras-produtos/"+recebida+"/recebimentos", map[string]any{"restante": true}), 201)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+recebida+"/situacao", map[string]any{"situacao_id": x.confirm}), 200)
	if n := len(contasDaOrigem(t, c, "pagar", "compra", recebida)); n != 2 {
		t.Fatalf("compra recebida em parte e confirmada: %d lançamentos", n)
	}

	// devolução ao fornecedor: abate o que está em aberto e, na parte já paga, vira crédito a receber (2.3.3)
	for _, p := range contasDaOrigem(t, c, "pagar", "compra", avista) {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+p["id"].(string)+"/baixas", map[string]any{}), 200)
	}
	expect(t, x.devolver(avista, "1"), 201)
	expect(t, x.devolver(prazo, "2"), 201)
	// a compra paga e devolvida lança o crédito do fornecedor
	pago := x.comprar(t, x.confirm)
	for _, p := range contasDaOrigem(t, c, "pagar", "compra", pago) {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+p["id"].(string)+"/baixas", map[string]any{}), 200)
	}
	expect(t, x.devolver(pago, "3"), 201)

	por := conferePlanoDeTodos(t, c)
	for _, o := range []string{"compra", "devolucao_compra"} {
		if por[o] == 0 {
			t.Fatalf("o fluxo não lançou nada da origem %s: %v", o, por)
		}
	}

	confereDREFechaComFinanceiro(t, c, "2026-11")
	confereDREFechaComFinanceiro(t, c, relogioFixo(t).Format("2006-01")) // o crédito do fornecedor lança na data de hoje

	// movimentação: tudo o que foi pago saiu do caixa e a DRE mostra o mesmo
	mes := relogioFixo(t).Format("2006-01")
	r = c.do("GET", "/v1/financeiro/dre?de="+mes+"&ate="+mes, nil)
	expect(t, r, 200)
	dre := r.M()
	if dre["fora_dre_total"] != "0.00" {
		t.Fatalf("movimento fora da DRE: %v", dre["fora_dre_total"])
	}
	res, _ := decimal.NewFromString(dre["resultado"].(string))
	if mexeu := saldoTotalContas(t, c).Sub(antes); !mexeu.Equal(res) {
		t.Fatalf("o caixa mexeu %s e a DRE por movimentação mostra %s", mexeu, res)
	}
}
