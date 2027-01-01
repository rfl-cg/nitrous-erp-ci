package app_test

import (
	"strings"
	"testing"
)

// financeiro-55: «Ratear» e «Data de competência» na conta fixa.
func TestContaFixaRateioECompetencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fixas Rateio")
	b := montarFin(t, c)
	rateio := func(a, bb string) []map[string]any {
		return []map[string]any{{"plano_conta_id": b.despesa, "centro_custo_id": b.centro, "percentual": a}, {"plano_conta_id": b.despesa2, "percentual": bb}}
	}
	fixa := func(extra map[string]any) map[string]any {
		m := map[string]any{"descricao": "Condomínio", "valor": "2.500,00", "forma_pagamento_id": b.boleto, "conta_bancaria_id": b.conta, "proximo_vencimento": "2099-12-05"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	// faturas devolve as contas a pagar da conta fixa, pela ordem do vencimento, com o detalhe (rateio incluído).
	faturas := func(descricao string) []map[string]any {
		t.Helper()
		r := c.do("GET", "/v1/financeiro/contas-a-pagar?de=2099-01-01&ate=2100-12-31&per_page=100&ordem=vencimento", nil)
		expect(t, r, 200)
		var out []map[string]any
		for _, x := range r.M()["items"].([]any) {
			m := x.(map[string]any)
			if m["descricao"] != descricao {
				continue
			}
			d := c.do("GET", "/v1/financeiro/contas-a-pagar/"+m["id"].(string), nil)
			expect(t, d, 200)
			out = append(out, d.M())
		}
		return out
	}
	linhas := func(v any) string {
		var out []string
		for _, x := range v.([]any) {
			m := x.(map[string]any)
			out = append(out, m["plano_conta_id"].(string)+"="+m["valor"].(string))
		}
		return strings.Join(out, " ")
	}
	sessentaQuarenta := b.despesa + "=1500.00 " + b.despesa2 + "=1000.00"

	// sem rateio nem plano de contas continua recusado; rateio que não fecha 100% também
	r := c.do("POST", "/v1/financeiro/contas-fixas", fixa(nil))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "plano_conta_id") {
		t.Fatalf("sem plano: %s", r.Body)
	}
	r = c.do("POST", "/v1/financeiro/contas-fixas", fixa(map[string]any{"rateio": rateio("60", "30")}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "rateio") {
		t.Fatalf("rateio incompleto: %s", r.Body)
	}

	// cadastro com rateio e competência própria: a 1ª fatura leva os dois
	r = c.do("POST", "/v1/financeiro/contas-fixas", fixa(map[string]any{"rateio": rateio("60", "40"), "competencia": "2099-11-01"}))
	expect(t, r, 201)
	cf := r.M()
	id := cf["id"].(string)
	if cf["competencia"] != "2099-12-01" || linhas(cf["rateio"]) != sessentaQuarenta || cf["plano_conta_id"] != b.despesa {
		t.Fatalf("conta fixa: %s", r.Body)
	}
	fs := faturas("Condomínio")
	if len(fs) != 1 || fs[0]["competencia"] != "2099-11-01" || fs[0]["vencimento"] != "2099-12-05" || linhas(fs[0]["rateio"]) != sessentaQuarenta || fs[0]["plano_conta_id"] != b.despesa {
		t.Fatalf("1ª fatura: %v", fs)
	}
	// a lista também traz o rateio
	l := c.do("GET", "/v1/financeiro/contas-fixas", nil).M()["items"].([]any)[0].(map[string]any)
	if linhas(l["rateio"]) != sessentaQuarenta || l["competencia"] != "2099-12-01" {
		t.Fatalf("lista: %v", l)
	}
	// a conta do plano usada só no modelo conta como em uso
	for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
		if p["id"] == b.despesa2 && p["em_uso"].(float64) != 2 { // a linha da fatura gerada e a do modelo
			t.Fatalf("em uso: %v", p["em_uso"])
		}
	}

	// mudar o rateio e a competência não toca no que já foi gerado; vale da próxima em diante
	r = c.do("PUT", "/v1/financeiro/contas-fixas/"+id, fixa(map[string]any{"rateio": rateio("20", "80"), "competencia": "2099-12-31"}))
	expect(t, r, 200)
	if r.M()["competencia"] != "2099-12-31" {
		t.Fatalf("competência editada: %s", r.Body)
	}
	r = c.do("POST", "/v1/financeiro/contas-fixas/"+id+"/gerar-agora", nil)
	expect(t, r, 200)
	if r.M()["competencia"] != "2100-01-31" {
		t.Fatalf("competência seguinte: %s", r.Body)
	}
	fs = faturas("Condomínio")
	if len(fs) != 2 || fs[0]["competencia"] != "2099-11-01" || linhas(fs[0]["rateio"]) != sessentaQuarenta {
		t.Fatalf("a fatura antiga mudou: %v", fs)
	}
	if fs[1]["competencia"] != "2099-12-31" || linhas(fs[1]["rateio"]) != b.despesa+"=500.00 "+b.despesa2+"=2000.00" {
		t.Fatalf("2ª fatura: %v", fs[1])
	}

	// tirar o rateio (e a competência) volta ao comportamento de sempre
	r = c.do("PUT", "/v1/financeiro/contas-fixas/"+id, fixa(map[string]any{"plano_conta_id": b.despesa}))
	expect(t, r, 200)
	if len(r.M()["rateio"].([]any)) != 0 || r.M()["competencia_fixa"] != false {
		t.Fatalf("sem rateio: %s", r.Body)
	}
	// sem competência fixa o campo segue vindo com a data gravada, como sempre; devolvê-la na edição não a fixa
	gravada, _ := r.M()["competencia"].(string)
	if len(gravada) != 10 {
		t.Fatalf("competência gravada: %s", r.Body)
	}
	for _, extra := range []map[string]any{{"competencia": gravada}, {"competencia": "2099-01-01", "competencia_fixa": false}} {
		extra["plano_conta_id"] = b.despesa
		r = c.do("PUT", "/v1/financeiro/contas-fixas/"+id, fixa(extra))
		expect(t, r, 200)
		if r.M()["competencia_fixa"] != false {
			t.Fatalf("não devia fixar a competência com %v: %s", extra, r.Body)
		}
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+id+"/gerar-agora", nil), 200)
	fs = faturas("Condomínio")
	if len(fs) != 3 || fs[2]["competencia"] != fs[2]["vencimento"] || len(fs[2]["rateio"].([]any)) != 0 {
		t.Fatalf("3ª fatura: %v", fs[2])
	}

	// série começada no dia 31: regravar com a competência lida não perde o fim de mês
	r = c.do("POST", "/v1/financeiro/contas-fixas", fixa(map[string]any{"descricao": "Licença", "plano_conta_id": b.despesa, "proximo_vencimento": "2099-01-31", "competencia": "2099-01-31"}))
	expect(t, r, 201)
	lic := r.M()
	if lic["competencia"] != "2099-02-28" {
		t.Fatalf("competência em fevereiro: %s", r.Body)
	}
	r = c.do("PUT", "/v1/financeiro/contas-fixas/"+lic["id"].(string), fixa(map[string]any{"descricao": "Licença", "plano_conta_id": b.despesa,
		"proximo_vencimento": lic["proximo_vencimento"], "competencia": lic["competencia"]}))
	expect(t, r, 200)
	r = c.do("POST", "/v1/financeiro/contas-fixas/"+lic["id"].(string)+"/gerar-agora", nil)
	expect(t, r, 200)
	if r.M()["competencia"] != "2099-03-31" || r.M()["proximo_vencimento"] != "2099-03-31" {
		t.Fatalf("a série volta ao dia 31: %s", r.Body)
	}

	// volta de imagem: a versão anterior troca o plano sem mexer nas linhas; o rateio velho não vale mais
	r = c.do("PUT", "/v1/financeiro/contas-fixas/"+id, fixa(map[string]any{"rateio": rateio("60", "40")}))
	expect(t, r, 200)
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE contas_fixas SET plano_conta_id = $2 WHERE id = $1`, id, b.despesa2); err != nil {
		t.Fatal(err)
	}
	r = c.do("GET", "/v1/financeiro/contas-fixas", nil)
	expect(t, r, 200)
	for _, x := range r.M()["items"].([]any) {
		if m := x.(map[string]any); m["id"] == id && (len(m["rateio"].([]any)) != 0 || m["plano_conta_id"] != b.despesa2) {
			t.Fatalf("rateio velho depois da troca de plano: %v", m)
		}
	}

	// excluir a conta fixa apaga o rateio do modelo (e deixa as faturas)
	r = c.do("PUT", "/v1/financeiro/contas-fixas/"+id, fixa(map[string]any{"rateio": rateio("50", "50")}))
	expect(t, r, 200)
	expect(t, c.do("DELETE", "/v1/financeiro/contas-fixas/"+id, nil), 204)
	var n int
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT count(*) FROM conta_fixa_rateios WHERE conta_fixa_id = $1`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rateio do modelo: %d %v", n, err)
	}
	if len(faturas("Condomínio")) != 3 {
		t.Fatal("as faturas ficam")
	}

	// outra empresa não usa as contas do plano desta no rateio
	outra, _ := h.empresa("Fixas Rateio B")
	bb := montarFin(t, outra)
	r = outra.do("POST", "/v1/financeiro/contas-fixas", map[string]any{"descricao": "x", "valor": "10", "forma_pagamento_id": bb.boleto, "conta_bancaria_id": bb.conta,
		"proximo_vencimento": "2099-12-05", "rateio": []map[string]any{{"plano_conta_id": b.despesa, "percentual": "100"}}})
	expect(t, r, 422)
}

// A geração em lote pula a conta fixa cuja competência própria cai em mês fechado (em vez de derrubar o lote).
func TestContaFixaCompetenciaEmPeriodoFechado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fixas Fechado")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-fixas", map[string]any{"descricao": "Aluguel", "valor": "100,00", "plano_conta_id": b.despesa, "forma_pagamento_id": b.boleto,
		"conta_bancaria_id": b.conta, "proximo_vencimento": relogioFixo(t).AddDate(0, 0, 2).Format("2006-01-02"), "competencia": "2020-01-31", "gerar_agora": false})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	fecharArea(t, c, "financeiro", "2020-12-31")
	r = c.do("POST", "/v1/financeiro/contas-fixas/gerar", nil)
	expect(t, r, 200)
	if r.M()["gerados"].(float64) != 0 {
		t.Fatalf("lote em período fechado: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-fixas/"+id+"/gerar-agora", nil), 409)
}
