package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// FIN-IDEM: Idempotency-Key nas cinco operações financeiras que antes duplicavam na repetição:
// adiantamento de cliente, compra no cartão da empresa, estorno no cartão da empresa,
// cadastro de conta fixa e «Gerar agora» de conta fixa.
func TestIdempotenciaFinIdemHTTP(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Fin Idem HTTP")
	tid := tenantDe(t, h, email)
	b := montarFin(t, c)

	rCli := c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cliente Fin Idem"))
	expect(t, rCli, 201)
	cli := rCli.M()["id"].(string)

	// 1) Adiantamento de cliente
	creditos := func() int {
		return contar(t, h, `SELECT count(*) FROM creditos_cliente WHERE tenant_id = $1`, tid)
	}
	adiant := func(valor string) map[string]any {
		return map[string]any{
			"cliente_id":         cli,
			"valor":              valor,
			"data":               "2020-05-10",
			"conta_bancaria_id":  b.conta,
			"forma_pagamento_id": b.din,
		}
	}
	a1 := c.doChave("POST", "/v1/financeiro/creditos-cliente", "fin-adiant-1", adiant("150,00"))
	expect(t, a1, 201)
	if a1.Header.Get("Idempotent-Replayed") != "" || creditos() != 1 || contaSaldo(t, c, b.conta) != "150.00" {
		t.Fatalf("adiantamento 1: %s (creditos=%d saldo=%s)", a1.Body, creditos(), contaSaldo(t, c, b.conta))
	}
	a2 := c.doChave("POST", "/v1/financeiro/creditos-cliente", "fin-adiant-1", adiant("150,00"))
	expect(t, a2, 201)
	if a2.Header.Get("Idempotent-Replayed") != "true" || !bytes.Equal(a1.Body, a2.Body) || creditos() != 1 || contaSaldo(t, c, b.conta) != "150.00" {
		t.Fatalf("adiantamento repetido duplicou: %s | %s (creditos=%d saldo=%s)", a1.Body, a2.Body, creditos(), contaSaldo(t, c, b.conta))
	}
	expect(t, c.doChave("POST", "/v1/financeiro/creditos-cliente", "fin-adiant-1", adiant("151,00")), 422)
	if creditos() != 1 {
		t.Fatalf("conflito de corpo criou adiantamento: %d", creditos())
	}
	expect(t, c.do("POST", "/v1/financeiro/creditos-cliente", adiant("50,00")), 201) // sem chave: como antes
	if creditos() != 2 || contaSaldo(t, c, b.conta) != "200.00" {
		t.Fatalf("sem chave não gravou adiantamento: creditos=%d saldo=%s", creditos(), contaSaldo(t, c, b.conta))
	}

	// 2) Compra no cartão da empresa (inclui conferência de limite: não pula na 1ª nem falha na repetição)
	rCard1 := c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Visa Idem 1", "dia_fechamento": 10, "dia_vencimento": 20, "limite": "100,00"})
	expect(t, rCard1, 201)
	card1 := rCard1.M()["id"].(string)
	rCard2 := c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": "Visa Idem 2", "dia_fechamento": 10, "dia_vencimento": 20, "limite": "500,00"})
	expect(t, rCard2, 201)
	card2 := rCard2.M()["id"].(string)
	comprasNoCartao := func(cid string) int {
		return contar(t, h, `SELECT count(*) FROM cartao_itens WHERE tenant_id = $1 AND cartao_id = $2 AND natureza = 'compra'`, tid, cid)
	}
	compra := func(valor string) map[string]any {
		return map[string]any{"data": "2020-03-05", "descricao": "Compra Idem", "valor": valor, "plano_conta_id": b.despesa, "parcelas": 1}
	}
	// limite não é pulado e erro não gasta a chave
	expect(t, c.doChave("POST", "/v1/financeiro/cartoes/"+card1+"/itens", "fin-compra-lim", compra("120,00")), 422)
	if comprasNoCartao(card1) != 0 {
		t.Fatalf("compra acima do limite gravou: %d", comprasNoCartao(card1))
	}
	// compra de 80 em limite de 100: repetir não dispara erro de limite (80+80 > 100) e devolve o original
	cp1 := c.doChave("POST", "/v1/financeiro/cartoes/"+card1+"/itens", "fin-compra-1", compra("80,00"))
	expect(t, cp1, 201)
	cp2 := c.doChave("POST", "/v1/financeiro/cartoes/"+card1+"/itens", "fin-compra-1", compra("80,00"))
	expect(t, cp2, 201)
	if cp2.Header.Get("Idempotent-Replayed") != "true" || !bytes.Equal(cp1.Body, cp2.Body) || comprasNoCartao(card1) != 1 {
		t.Fatalf("compra repetida duplicou: %s | %s (qtd=%d)", cp1.Body, cp2.Body, comprasNoCartao(card1))
	}
	if usado := c.do("GET", "/v1/financeiro/cartoes/"+card1, nil).M()["limite_usado"]; usado != "80.00" {
		t.Fatalf("limite usado após repetição: %v", usado)
	}
	expect(t, c.doChave("POST", "/v1/financeiro/cartoes/"+card1+"/itens", "fin-compra-1", compra("81,00")), 422)
	expect(t, c.doChave("POST", "/v1/financeiro/cartoes/"+card2+"/itens", "fin-compra-1", compra("80,00")), 422) // outro cartão no caminho: conflito
	if comprasNoCartao(card2) != 0 {
		t.Fatalf("chave de outro cartão lançou no card2: %d", comprasNoCartao(card2))
	}
	expect(t, c.do("POST", "/v1/financeiro/cartoes/"+card1+"/itens", compra("10,00")), 201) // sem chave: como antes
	if comprasNoCartao(card1) != 2 {
		t.Fatalf("sem chave não lançou segunda compra: %d", comprasNoCartao(card1))
	}

	// 3) Estorno no cartão da empresa (parcial, total no limite do saldo e conflito)
	var cp1Itens []map[string]any
	cp1.JSON(&cp1Itens)
	itemCompra1 := cp1Itens[0]["id"].(string)
	cpCard2 := c.do("POST", "/v1/financeiro/cartoes/"+card2+"/itens", compra("100,00"))
	expect(t, cpCard2, 201)
	var cp2Itens []map[string]any
	cpCard2.JSON(&cp2Itens)
	itemCompra2 := cp2Itens[0]["id"].(string)
	estornosDoItem := func(orig string) int {
		return contar(t, h, `SELECT count(*) FROM cartao_itens WHERE tenant_id = $1 AND natureza = 'estorno' AND item_origem_id = $2`, tid, orig)
	}
	estPath1 := "/v1/financeiro/cartoes/itens/" + itemCompra1 + "/estorno"
	// acima do saldo da compra: recusado e não grava
	expect(t, c.doChave("POST", estPath1, "fin-est-lim", map[string]any{"data": "2020-03-08", "valor": "90,00"}), 422)
	// estorno parcial: repetir devolve o original e cria um só estorno
	es1 := c.doChave("POST", estPath1, "fin-est-1", map[string]any{"data": "2020-03-08", "valor": "30,00"})
	expect(t, es1, 201)
	es2 := c.doChave("POST", estPath1, "fin-est-1", map[string]any{"data": "2020-03-08", "valor": "30,00"})
	expect(t, es2, 201)
	if es2.Header.Get("Idempotent-Replayed") != "true" || !bytes.Equal(es1.Body, es2.Body) || estornosDoItem(itemCompra1) != 1 {
		t.Fatalf("estorno parcial repetido duplicou: %s | %s (qtd=%d)", es1.Body, es2.Body, estornosDoItem(itemCompra1))
	}
	expect(t, c.doChave("POST", estPath1, "fin-est-1", map[string]any{"data": "2020-03-08", "valor": "25,00"}), 422)
	expect(t, c.doChave("POST", "/v1/financeiro/cartoes/itens/"+itemCompra2+"/estorno", "fin-est-1", map[string]any{"data": "2020-03-08", "valor": "30,00"}), 422)
	// estorno do saldo restante inteiro (50,00): repetir não falha por saldo zerado
	esTot1 := c.doChave("POST", estPath1, "fin-est-total", map[string]any{"data": "2020-03-09", "valor": "50,00"})
	expect(t, esTot1, 201)
	esTot2 := c.doChave("POST", estPath1, "fin-est-total", map[string]any{"data": "2020-03-09", "valor": "50,00"})
	expect(t, esTot2, 201)
	if esTot2.Header.Get("Idempotent-Replayed") != "true" || !bytes.Equal(esTot1.Body, esTot2.Body) || estornosDoItem(itemCompra1) != 2 {
		t.Fatalf("estorno total repetido: %s | %s (qtd=%d)", esTot1.Body, esTot2.Body, estornosDoItem(itemCompra1))
	}
	// nova chave com saldo zerado continua sendo recusada (conferência de limite não foi pulada)
	expect(t, c.doChave("POST", estPath1, "fin-est-excesso", map[string]any{"data": "2020-03-09", "valor": "1,00"}), 422)
	// sem chave: comportamento atual (dois estornos parciais)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/itens/"+itemCompra2+"/estorno", map[string]any{"data": "2020-03-08", "valor": "20,00"}), 201)
	expect(t, c.do("POST", "/v1/financeiro/cartoes/itens/"+itemCompra2+"/estorno", map[string]any{"data": "2020-03-08", "valor": "20,00"}), 201)
	if estornosDoItem(itemCompra2) != 2 {
		t.Fatalf("estornos sem chave: %d", estornosDoItem(itemCompra2))
	}

	// 4) Cadastro de conta fixa (com gerar_agora=true: uma conta fixa e uma fatura)
	fixas := func() int {
		return contar(t, h, `SELECT count(*) FROM contas_fixas WHERE tenant_id = $1 AND deleted_at IS NULL`, tid)
	}
	faturasDaFixa := func(fid string) int {
		return contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND conta_fixa_id = $2`, tid, fid)
	}
	fixaCorpo := func(valor string, gerarAgora bool, vezes int) map[string]any {
		m := map[string]any{
			"descricao":          "Aluguel Fixa Idem",
			"valor":              valor,
			"plano_conta_id":     b.despesa,
			"forma_pagamento_id": b.boleto,
			"conta_bancaria_id":  b.conta,
			"intervalo":          1,
			"unidade":            "mes",
			"proximo_vencimento": "2026-12-10",
			"gerar_dias_antes":   5,
			"gerar_agora":        gerarAgora,
		}
		if vezes > 0 {
			m["repeticao"] = "vezes"
			m["repeticao_vezes"] = vezes
		} else {
			m["repeticao"] = "sempre"
		}
		return m
	}
	fx1 := c.doChave("POST", "/v1/financeiro/contas-fixas", "fin-fixa-1", fixaCorpo("500,00", true, 0))
	expect(t, fx1, 201)
	fxID := fx1.M()["id"].(string)
	fx2 := c.doChave("POST", "/v1/financeiro/contas-fixas", "fin-fixa-1", fixaCorpo("500,00", true, 0))
	expect(t, fx2, 201)
	if fx2.Header.Get("Idempotent-Replayed") != "true" || !bytes.Equal(fx1.Body, fx2.Body) || fixas() != 1 || faturasDaFixa(fxID) != 1 {
		t.Fatalf("conta fixa repetida duplicou: %s | %s (fixas=%d faturas=%d)", fx1.Body, fx2.Body, fixas(), faturasDaFixa(fxID))
	}
	expect(t, c.doChave("POST", "/v1/financeiro/contas-fixas", "fin-fixa-1", fixaCorpo("501,00", true, 0)), 422)
	if fixas() != 1 {
		t.Fatalf("conflito de conta fixa gravou: %d", fixas())
	}
	fxSemChave := c.do("POST", "/v1/financeiro/contas-fixas", fixaCorpo("200,00", false, 2))
	expect(t, fxSemChave, 201)
	fxLimiteID := fxSemChave.M()["id"].(string)
	if fixas() != 2 {
		t.Fatalf("sem chave não gravou conta fixa: %d", fixas())
	}

	// 5) «Gerar agora» de conta fixa (inclui limite de repetições: repetir na última devolve a original; nova chave falha 409)
	gerarPath := "/v1/financeiro/contas-fixas/" + fxLimiteID + "/gerar-agora"
	g1 := c.doChave("POST", gerarPath, "fin-gerar-1", nil)
	expect(t, g1, 200)
	g2 := c.doChave("POST", gerarPath, "fin-gerar-1", nil)
	expect(t, g2, 200)
	if g2.Header.Get("Idempotent-Replayed") != "true" || !bytes.Equal(g1.Body, g2.Body) || faturasDaFixa(fxLimiteID) != 1 || g2.M()["gerados"] != float64(1) {
		t.Fatalf("gerar-agora repetido duplicou: %s | %s (faturas=%d)", g1.Body, g2.Body, faturasDaFixa(fxLimiteID))
	}
	// mesma chave em outra conta fixa: conflito (id no caminho entra no hash)
	expect(t, c.doChave("POST", "/v1/financeiro/contas-fixas/"+fxID+"/gerar-agora", "fin-gerar-1", nil), 422)
	if faturasDaFixa(fxID) != 1 {
		t.Fatalf("chave de outra fixa gerou fatura em fxID: %d", faturasDaFixa(fxID))
	}
	// segunda (e última) repetição: encerra a conta fixa; repetir com a mesma chave devolve a original em vez de 409
	gUlt1 := c.doChave("POST", gerarPath, "fin-gerar-2", nil)
	expect(t, gUlt1, 200)
	if gUlt1.M()["situacao"] != "encerrada" || faturasDaFixa(fxLimiteID) != 2 {
		t.Fatalf("última repetição: %s (faturas=%d)", gUlt1.Body, faturasDaFixa(fxLimiteID))
	}
	gUlt2 := c.doChave("POST", gerarPath, "fin-gerar-2", nil)
	expect(t, gUlt2, 200)
	if gUlt2.Header.Get("Idempotent-Replayed") != "true" || !bytes.Equal(gUlt1.Body, gUlt2.Body) || faturasDaFixa(fxLimiteID) != 2 {
		t.Fatalf("repetição na última fatura: %s | %s (faturas=%d)", gUlt1.Body, gUlt2.Body, faturasDaFixa(fxLimiteID))
	}
	// nova chave na conta encerrada continua sendo recusada (regra de limite não foi pulada)
	expect(t, c.doChave("POST", gerarPath, "fin-gerar-3", nil), 409)
	// sem chave: gera novamente a cada chamada
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+fxID+"/gerar-agora", nil), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+fxID+"/gerar-agora", nil), 200)
	if faturasDaFixa(fxID) != 3 {
		t.Fatalf("gerar-agora sem chave: %d faturas", faturasDaFixa(fxID))
	}
}

// Concorrência (mesma chave simultânea = um registro só) e isolamento entre empresas (B nunca vê a chave de A) nas 5 operações.
func TestIdempotenciaFinIdemConcorrenciaEIsolamento(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Fin Idem Iso A")
	b, emailB := h.empresa("Fin Idem Iso B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	fa, fb := montarFin(t, a), montarFin(t, b)

	novoCli := func(c *client, doc, nome string) string {
		r := c.do("POST", "/v1/clientes", clientePJ(doc, nome))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	cliA := novoCli(a, "42407426000104", "Cli Iso A")
	cliB := novoCli(b, "11222333000181", "Cli Iso B")

	novoCard := func(c *client, nome string) string {
		r := c.do("POST", "/v1/financeiro/cartoes", map[string]any{"nome": nome, "dia_fechamento": 10, "dia_vencimento": 20, "limite": "10.000,00"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	cardA, cardB := novoCard(a, "Card Iso A"), novoCard(b, "Card Iso B")

	compraBase := func(c *client, card string, f finBase) string {
		r := c.do("POST", "/v1/financeiro/cartoes/"+card+"/itens", map[string]any{
			"data": "2020-03-05", "descricao": "Compra Base Estorno", "valor": "500,00", "plano_conta_id": f.despesa, "parcelas": 1,
		})
		expect(t, r, 201)
		var l []map[string]any
		r.JSON(&l)
		return l[0]["id"].(string)
	}
	itemA, itemB := compraBase(a, cardA, fa), compraBase(b, cardB, fb)

	fixaBase := func(c *client, f finBase) string {
		r := c.do("POST", "/v1/financeiro/contas-fixas", map[string]any{
			"descricao": "Base Gerar", "valor": "100,00", "plano_conta_id": f.despesa, "forma_pagamento_id": f.boleto,
			"conta_bancaria_id": f.conta, "intervalo": 1, "unidade": "mes", "proximo_vencimento": "2026-12-10", "gerar_agora": false,
		})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	fixaGerarA, fixaGerarB := fixaBase(a, fa), fixaBase(b, fb)

	correr := func(nome, path, chave string, okStatus int, body any, contarRegistros func() int) {
		t.Helper()
		const n = 8
		var wg sync.WaitGroup
		res := make([]resp, n)
		start := make(chan struct{})
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				res[i] = a.doChave("POST", path, chave, body)
			}()
		}
		close(start)
		wg.Wait()
		corpos := map[string]bool{}
		execucoes := 0
		for _, r := range res {
			switch r.Status {
			case okStatus:
				corpos[string(r.Body)] = true
				if r.Header.Get("Idempotent-Replayed") == "" {
					execucoes++
				}
			case 409:
			default:
				t.Fatalf("%s corrida: status inesperado %d: %s", nome, r.Status, r.Body)
			}
		}
		if len(corpos) != 1 || execucoes != 1 {
			t.Fatalf("%s corrida: respostas distintas=%d execucoes=%d", nome, len(corpos), execucoes)
		}
		if got := contarRegistros(); got != 1 {
			t.Fatalf("%s corrida: registros=%d (esperava 1)", nome, got)
		}
		// após terminar, repetir devolve a mesma resposta
		rFinal := a.doChave("POST", path, chave, body)
		expect(t, rFinal, okStatus)
		if rFinal.Header.Get("Idempotent-Replayed") != "true" || !corpos[string(rFinal.Body)] {
			t.Fatalf("%s replay pós-corrida falhou: %s", nome, rFinal.Body)
		}
	}

	// Corrida na empresa A + isolamento na empresa B com a mesma chave nas 5 operações
	correr("adiantamento", "/v1/financeiro/creditos-cliente", "iso-adiant", 201,
		map[string]any{"cliente_id": cliA, "valor": "100,00", "data": "2020-05-10", "conta_bancaria_id": fa.conta, "forma_pagamento_id": fa.din},
		func() int { return contar(t, h, `SELECT count(*) FROM creditos_cliente WHERE tenant_id = $1`, tA) })
	rb := b.doChave("POST", "/v1/financeiro/creditos-cliente", "iso-adiant",
		map[string]any{"cliente_id": cliB, "valor": "100,00", "data": "2020-05-10", "conta_bancaria_id": fb.conta, "forma_pagamento_id": fb.din})
	expect(t, rb, 201)
	if rb.Header.Get("Idempotent-Replayed") != "" || contar(t, h, `SELECT count(*) FROM creditos_cliente WHERE tenant_id = $1`, tB) != 1 {
		t.Fatalf("isolamento adiantamento B: %s", rb.Body)
	}

	correr("compra-cartao", "/v1/financeiro/cartoes/"+cardA+"/itens", "iso-compra", 201,
		map[string]any{"data": "2020-03-06", "descricao": "Corrida Cartao", "valor": "75,00", "plano_conta_id": fa.despesa, "parcelas": 1},
		func() int {
			return contar(t, h, `SELECT count(*) FROM cartao_itens WHERE tenant_id = $1 AND descricao = 'Corrida Cartao'`, tA)
		})
	rb = b.doChave("POST", "/v1/financeiro/cartoes/"+cardB+"/itens", "iso-compra",
		map[string]any{"data": "2020-03-06", "descricao": "Corrida Cartao", "valor": "75,00", "plano_conta_id": fb.despesa, "parcelas": 1})
	expect(t, rb, 201)
	if rb.Header.Get("Idempotent-Replayed") != "" || contar(t, h, `SELECT count(*) FROM cartao_itens WHERE tenant_id = $1 AND descricao = 'Corrida Cartao'`, tB) != 1 {
		t.Fatalf("isolamento compra cartao B: %s", rb.Body)
	}

	correr("estorno-cartao", "/v1/financeiro/cartoes/itens/"+itemA+"/estorno", "iso-estorno", 201,
		map[string]any{"data": "2020-03-08", "valor": "50,00"},
		func() int {
			return contar(t, h, `SELECT count(*) FROM cartao_itens WHERE tenant_id = $1 AND natureza = 'estorno' AND item_origem_id = $2`, tA, itemA)
		})
	rb = b.doChave("POST", "/v1/financeiro/cartoes/itens/"+itemB+"/estorno", "iso-estorno",
		map[string]any{"data": "2020-03-08", "valor": "50,00"})
	expect(t, rb, 201)
	if rb.Header.Get("Idempotent-Replayed") != "" || contar(t, h, `SELECT count(*) FROM cartao_itens WHERE tenant_id = $1 AND natureza = 'estorno' AND item_origem_id = $2`, tB, itemB) != 1 {
		t.Fatalf("isolamento estorno cartao B: %s", rb.Body)
	}

	correr("criar-fixa", "/v1/financeiro/contas-fixas", "iso-fixa", 201,
		map[string]any{"descricao": "Corrida Fixa", "valor": "90,00", "plano_conta_id": fa.despesa, "forma_pagamento_id": fa.boleto, "conta_bancaria_id": fa.conta, "proximo_vencimento": "2026-12-10", "gerar_agora": true},
		func() int {
			return contar(t, h, `SELECT count(*) FROM contas_fixas WHERE tenant_id = $1 AND descricao = 'Corrida Fixa'`, tA)
		})
	rb = b.doChave("POST", "/v1/financeiro/contas-fixas", "iso-fixa",
		map[string]any{"descricao": "Corrida Fixa", "valor": "90,00", "plano_conta_id": fb.despesa, "forma_pagamento_id": fb.boleto, "conta_bancaria_id": fb.conta, "proximo_vencimento": "2026-12-10", "gerar_agora": true})
	expect(t, rb, 201)
	if rb.Header.Get("Idempotent-Replayed") != "" || contar(t, h, `SELECT count(*) FROM contas_fixas WHERE tenant_id = $1 AND descricao = 'Corrida Fixa'`, tB) != 1 {
		t.Fatalf("isolamento criar fixa B: %s", rb.Body)
	}

	correr("gerar-agora", "/v1/financeiro/contas-fixas/"+fixaGerarA+"/gerar-agora", "iso-gerar", 200, nil,
		func() int {
			return contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND conta_fixa_id = $2`, tA, fixaGerarA)
		})
	rb = b.doChave("POST", "/v1/financeiro/contas-fixas/"+fixaGerarB+"/gerar-agora", "iso-gerar", nil)
	expect(t, rb, 200)
	if rb.Header.Get("Idempotent-Replayed") != "" || contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND conta_fixa_id = $2`, tB, fixaGerarB) != 1 {
		t.Fatalf("isolamento gerar-agora B: %s", rb.Body)
	}
}

// janelaDaFilaPassada confere que repetir um pedido já aprovado, com a mesma chave, devolve esse pedido e o resultado gravado, sem
// criar outro (GRAVA-76). Depois envelhece o pedido para além das 24 horas da fila: a chamada seguinte volta a pedir aprovação, e
// a repetição passa a depender da chave no próprio service.
func janelaDaFilaPassada(t *testing.T, h *harness, c *client, ag *agenteMCP, ferramenta string, args, primeira map[string]any) {
	t.Helper()
	pedidos := func() int {
		return contar76(t, h, `SELECT count(*) FROM mcp_aprovacoes WHERE ferramenta = $1`, ferramenta)
	}
	antes := pedidos()
	res := ag.chama(ferramenta, args)
	m, ok := res.StructuredContent.(map[string]any)
	if res.IsError || !ok || m["estado"] != "aprovada" || m["aguardando_aprovacao"] != false || pedidos() != antes {
		t.Fatalf("%s: a repetição devolve o pedido aprovado: %s", ferramenta, textoMCP(res))
	}
	id := m["pedido_id"].(string)
	r := c.do("GET", "/v1/aprovacoes-mcp/"+id, nil)
	expect(t, r, 200)
	if !reflect.DeepEqual(r.M()["resultado"], any(primeira)) {
		t.Fatalf("%s: o pedido devolvido não é o aprovado: %v | %v", ferramenta, r.M()["resultado"], primeira)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE mcp_aprovacoes SET decidida_em = now() - interval '25 hours' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

// MCP: registrar_adiantamento_cliente, salvar_conta_fixa (criação) e gerar_fatura_conta_fixa com idempotency_key.
// A aprovação humana não é pulada; repetir com a mesma chave devolve a mesma resposta sem gravar de novo; outro corpo dá conflito;
// sem chave segue o comportamento atual; outra empresa nunca vê a chave.
func TestIdempotenciaFinIdemMCP(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Fin Idem MCP A")
	b, emailB := h.empresa("Fin Idem MCP B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	fa, fb := montarFin(t, a), montarFin(t, b)

	regrasMCP(t, a, true, map[string]string{"financeiro": "pedir"})
	regrasMCP(t, b, true, map[string]string{"financeiro": "pedir"})
	agA, _ := novoAgente(t, h, a, "Agente Fin Idem A")
	agB, _ := novoAgente(t, h, b, "Agente Fin Idem B")

	rCliA := a.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cli MCP Idem A"))
	expect(t, rCliA, 201)
	cliA := rCliA.M()["id"].(string)
	rCliB := b.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cli MCP Idem B"))
	expect(t, rCliB, 201)
	cliB := rCliB.M()["id"].(string)

	// 1) registrar_adiantamento_cliente: aprovação exigida, replay igual, conflito de corpo, sem chave e isolamento B
	argsAdA := map[string]any{
		"cliente_id":         cliA,
		"valor":              "120,00",
		"data":               "2020-05-10",
		"conta_bancaria_id":  fa.conta,
		"forma_pagamento_id": fa.din,
		"idempotency_key":    "mcp-fin-adiant-1",
	}
	ad1 := aprovadaOK(t, a, agA, "registrar_adiantamento_cliente", argsAdA)
	janelaDaFilaPassada(t, h, a, agA, "registrar_adiantamento_cliente", argsAdA, ad1)
	ad2 := aprovadaOK(t, a, agA, "registrar_adiantamento_cliente", argsAdA)
	if ad1["id"] != ad2["id"] || contar(t, h, `SELECT count(*) FROM creditos_cliente WHERE tenant_id = $1`, tA) != 1 {
		t.Fatalf("MCP registrar_adiantamento_cliente repetido duplicou: %v | %v", ad1, ad2)
	}
	argsAdOutro := maps.Clone(argsAdA)
	argsAdOutro["valor"] = "121,00"
	if _, e := aprovada(t, a, agA, "registrar_adiantamento_cliente", argsAdOutro); !strings.Contains(e, "Idempotency-Key") {
		t.Fatalf("MCP registrar_adiantamento_cliente conflito esperado, veio: %q", e)
	}
	argsAdSemChave := maps.Clone(argsAdA)
	delete(argsAdSemChave, "idempotency_key")
	ad3 := aprovadaOK(t, a, agA, "registrar_adiantamento_cliente", argsAdSemChave)
	if ad3["id"] == ad1["id"] || contar(t, h, `SELECT count(*) FROM creditos_cliente WHERE tenant_id = $1`, tA) != 2 {
		t.Fatalf("MCP registrar_adiantamento_cliente sem chave não gravou outro: %v", ad3)
	}
	adB := aprovadaOK(t, b, agB, "registrar_adiantamento_cliente", map[string]any{
		"cliente_id": cliB, "valor": "120,00", "data": "2020-05-10", "conta_bancaria_id": fb.conta, "forma_pagamento_id": fb.din, "idempotency_key": "mcp-fin-adiant-1",
	})
	if adB["id"] == ad1["id"] || contar(t, h, `SELECT count(*) FROM creditos_cliente WHERE tenant_id = $1`, tB) != 1 {
		t.Fatalf("MCP isolamento adiantamento B: %v", adB)
	}

	// 2) salvar_conta_fixa (criação): aprovação exigida, replay igual, conflito, sem chave e isolamento B
	contaFixa := func(f finBase, valor string, gerarAgora bool) map[string]any {
		return map[string]any{
			"descricao":          "Fixa MCP Idem",
			"valor":              valor,
			"plano_conta_id":     f.despesa,
			"forma_pagamento_id": f.boleto,
			"conta_bancaria_id":  f.conta,
			"proximo_vencimento": "2026-12-10",
			"gerar_agora":        gerarAgora,
		}
	}
	argsFxA := map[string]any{"conta": contaFixa(fa, "300,00", true), "idempotency_key": "mcp-fin-fixa-1"}
	fx1 := aprovadaOK(t, a, agA, "salvar_conta_fixa", argsFxA)
	janelaDaFilaPassada(t, h, a, agA, "salvar_conta_fixa", argsFxA, fx1)
	fx2 := aprovadaOK(t, a, agA, "salvar_conta_fixa", argsFxA)
	b1, _ := json.Marshal(fx1)
	b2, _ := json.Marshal(fx2)
	if !bytes.Equal(b1, b2) || contar(t, h, `SELECT count(*) FROM contas_fixas WHERE tenant_id = $1 AND deleted_at IS NULL`, tA) != 1 ||
		contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND conta_fixa_id = $2`, tA, fx1["id"]) != 1 {
		t.Fatalf("MCP salvar_conta_fixa repetido duplicou: %s | %s", b1, b2)
	}
	if _, e := aprovada(t, a, agA, "salvar_conta_fixa", map[string]any{"conta": contaFixa(fa, "301,00", true), "idempotency_key": "mcp-fin-fixa-1"}); !strings.Contains(e, "Idempotency-Key") {
		t.Fatalf("MCP salvar_conta_fixa conflito esperado, veio: %q", e)
	}
	fxSem := aprovadaOK(t, a, agA, "salvar_conta_fixa", map[string]any{"conta": contaFixa(fa, "150,00", false)})
	if fxSem["id"] == fx1["id"] || contar(t, h, `SELECT count(*) FROM contas_fixas WHERE tenant_id = $1 AND deleted_at IS NULL`, tA) != 2 {
		t.Fatalf("MCP salvar_conta_fixa sem chave não gravou outra: %v", fxSem)
	}
	fxB := aprovadaOK(t, b, agB, "salvar_conta_fixa", map[string]any{"conta": contaFixa(fb, "300,00", false), "idempotency_key": "mcp-fin-fixa-1"})
	if fxB["id"] == fx1["id"] || contar(t, h, `SELECT count(*) FROM contas_fixas WHERE tenant_id = $1 AND deleted_at IS NULL`, tB) != 1 {
		t.Fatalf("MCP isolamento salvar_conta_fixa B: %v", fxB)
	}

	// 3) gerar_fatura_conta_fixa: aprovação exigida, replay igual, conflito com outro id, sem chave e isolamento B
	fx1ID := fx1["id"].(string)
	fxSemID := fxSem["id"].(string)
	fxBID := fxB["id"].(string)
	g1 := aprovadaOK(t, a, agA, "gerar_fatura_conta_fixa", map[string]any{"id": fx1ID, "idempotency_key": "mcp-fin-gerar-1"})
	janelaDaFilaPassada(t, h, a, agA, "gerar_fatura_conta_fixa", map[string]any{"id": fx1ID, "idempotency_key": "mcp-fin-gerar-1"}, g1)
	g2 := aprovadaOK(t, a, agA, "gerar_fatura_conta_fixa", map[string]any{"id": fx1ID, "idempotency_key": "mcp-fin-gerar-1"})
	gb1, _ := json.Marshal(g1)
	gb2, _ := json.Marshal(g2)
	if !bytes.Equal(gb1, gb2) || contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND conta_fixa_id = $2`, tA, fx1ID) != 2 {
		t.Fatalf("MCP gerar_fatura_conta_fixa repetido duplicou: %s | %s", gb1, gb2)
	}
	if _, e := aprovada(t, a, agA, "gerar_fatura_conta_fixa", map[string]any{"id": fxSemID, "idempotency_key": "mcp-fin-gerar-1"}); !strings.Contains(e, "Idempotency-Key") {
		t.Fatalf("MCP gerar_fatura_conta_fixa conflito com outro id esperado, veio: %q", e)
	}
	aprovadaOK(t, a, agA, "gerar_fatura_conta_fixa", map[string]any{"id": fxSemID})
	aprovadaOK(t, a, agA, "gerar_fatura_conta_fixa", map[string]any{"id": fxSemID})
	if contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND conta_fixa_id = $2`, tA, fxSemID) != 2 {
		t.Fatalf("MCP gerar_fatura_conta_fixa sem chave não gerou duas faturas")
	}
	gB := aprovadaOK(t, b, agB, "gerar_fatura_conta_fixa", map[string]any{"id": fxBID, "idempotency_key": "mcp-fin-gerar-1"})
	if gB["gerados"] != float64(1) || contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND conta_fixa_id = $2`, tB, fxBID) != 1 {
		t.Fatalf("MCP isolamento gerar_fatura_conta_fixa B: %v", gB)
	}
}
