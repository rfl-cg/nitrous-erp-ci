package app_test

import "testing"

func TestEdicaoConcorrenteAuxiliaresFinanceiros(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edição Financeiro")
	b := montarFin(t, c)
	var mae string
	for _, plano := range lista(t, c, "/v1/financeiro/plano-contas") {
		if plano["codigo"] == "1.2" {
			mae = plano["id"].(string)
		}
	}
	for _, caso := range []struct {
		rota   string
		campos map[string]any
	}{
		{"/v1/centros-custo", map[string]any{"nome": "Centro versionado"}},
		{"/v1/financeiro/contas-bancarias", map[string]any{"nome": "Conta versionada"}},
		{"/v1/financeiro/contas-fixas", map[string]any{
			"descricao": "Conta fixa versionada", "valor": "500", "plano_conta_id": b.despesa,
			"forma_pagamento_id": b.boleto, "conta_bancaria_id": b.conta, "proximo_vencimento": "2099-12-05", "gerar_agora": false,
		}},
		{"/v1/financeiro/plano-contas", map[string]any{"nome": "Plano versionado", "conta_mae_id": mae}},
		{"/v1/financeiro/categorias-dre", map[string]any{"nome": "Categoria versionada", "tipo": "despesa"}},
		{"/v1/financeiro/formas-pagamento", map[string]any{"nome": "Forma versionada", "tipo": "pix"}},
		{"/v1/financeiro/tabelas-rateio", map[string]any{
			"nome": "Rateio versionado", "disponivel_em": "pagar",
			"itens": []map[string]any{{"plano_conta_id": b.despesa, "percentual": "100"}},
		}},
		{"/v1/financeiro/conciliacao/regras", map[string]any{"nome": "Regra versionada", "texto": "tarifa", "acao": "baixar"}},
	} {
		t.Run(caso.rota, func(t *testing.T) {
			r := c.do("POST", caso.rota, caso.campos)
			expect(t, r, 201)
			testarEdicaoVersionadaHTTP(t, c, caso.rota+"/"+r.M()["id"].(string), r.M()["atualizado_em"], caso.campos)
		})
	}

	rota := "/v1/financeiro/formas-pagamento/" + b.boleto + "/boleto"
	r := c.do("GET", rota, nil)
	expect(t, r, 200)
	testarEdicaoVersionadaHTTP(t, c, rota, r.M()["atualizado_em"], configBB(b.conta))
}

func TestEdicaoConcorrenteOrdemDRE(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Edição Ordem DRE")
	const base = "/v1/financeiro/categorias-dre"
	var ids []string
	versoes := map[string]string{}
	ordens := map[string]int{}
	for _, cat := range lista(t, c, base) {
		id := cat["id"].(string)
		ids = append(ids, id)
		versoes[id] = cat["atualizado_em"].(string)
		ordens[id] = int(cat["ordem"].(float64))
	}
	ids[0], ids[1] = ids[1], ids[0]
	body := map[string]any{"ids": ids, "versoes": versoes, "ordens": ordens}
	r := c.do("PUT", base+"/ordem", body)
	expect(t, r, 200)
	var atual []map[string]any
	r.JSON(&atual)
	for _, cat := range atual {
		if cat["atualizado_em"] != versoes[cat["id"].(string)] {
			t.Fatal("a reordenação alterou a versão da ficha")
		}
	}
	verificarConflitoEdicaoHTTP(t, c, base+"/ordem", body)
	expect(t, c.do("PUT", base+"/ordem", map[string]any{"ids": ids}), 200)
}

func TestEdicaoConcorrenteCobranca(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobrança versionada")
	const base = "/v1/financeiro/cobranca"
	cfg := x.c.do("GET", base+"/config", nil)
	expect(t, cfg, 200)
	loja := cfg.M()["lojas"].([]any)[0].(map[string]any)
	testarEdicaoVersionadaHTTP(t, x.c, base+"/lojas/"+x.loja, loja["atualizado_em"], corpoLoja(nil))
	testarEdicaoVersionadaHTTP(t, x.c, base+"/passos", cfg.M()["atualizado_em"], map[string]any{"passos": []any{}})

	id := x.receberVencida(t, h, x.cliente, "100", -1)
	ficha := x.c.do("GET", base+"/contas/"+id, nil)
	expect(t, ficha, 200)
	rotaCliente := "/v1/clientes/" + x.cliente
	clienteAntes := x.c.do("GET", rotaCliente, nil)
	expect(t, clienteAntes, 200)
	testarEdicaoVersionadaHTTP(t, x.c, base+"/clientes/"+x.cliente+"/saida", ficha.M()["atualizado_em"], map[string]any{"sair": true})
	clienteDepois := x.c.do("GET", rotaCliente, nil)
	expect(t, clienteDepois, 200)
	if clienteDepois.M()["atualizado_em"] != clienteAntes.M()["atualizado_em"] {
		t.Fatal("a saída da régua avançou a versão do cadastro do cliente")
	}
}

func TestEdicaoConcorrenteCobrancaConfigAtomica(t *testing.T) {
	h := setup(t)
	x := novaCobranca(t, h, "Cobrança em conjunto")
	const rota = "/v1/financeiro/cobranca/config"
	cfg := x.c.do("GET", rota, nil)
	expect(t, cfg, 200)
	loja := cfg.M()["lojas"].([]any)[0].(map[string]any)
	versaoPassos := cfg.M()["atualizado_em"]
	expect(t, x.c.do("PUT", "/v1/financeiro/cobranca/passos", map[string]any{
		"versao": versaoPassos, "passos": []any{},
	}), 200)
	alteracaoLoja := corpoLoja(map[string]any{"loja_id": x.loja, "versao": loja["atualizado_em"], "multa_pct": "2"})
	alteracao := map[string]any{
		"lojas": []any{alteracaoLoja},
		"regua": map[string]any{"versao": versaoPassos, "passos": []any{}},
	}
	verificarConflitoEdicaoHTTP(t, x.c, rota, alteracao)
	depois := x.c.do("GET", rota, nil)
	expect(t, depois, 200)
	if depois.M()["lojas"].([]any)[0].(map[string]any)["atualizado_em"] != loja["atualizado_em"] {
		t.Fatal("a loja foi alterada apesar do conflito na régua")
	}
	delete(alteracao, "regua")
	expect(t, x.c.do("PUT", rota, alteracao), 200)
	salva := x.c.do("GET", rota, nil)
	expect(t, salva, 200)
	if salva.M()["atualizado_em"] != depois.M()["atualizado_em"] {
		t.Fatal("a régua foi alterada ao salvar só a loja")
	}
}

func testarEdicaoVersionadaHTTP(t *testing.T, c *client, rota string, versao any, campos map[string]any) {
	t.Helper()
	if v, ok := versao.(string); !ok || v == "" {
		t.Fatalf("versão ausente em %s: %v", rota, versao)
	}
	campos["versao"] = versao
	expect(t, c.do("PUT", rota, campos), 200)
	verificarConflitoEdicaoHTTP(t, c, rota, campos)
	delete(campos, "versao")
	expect(t, c.do("PUT", rota, campos), 200)
}
