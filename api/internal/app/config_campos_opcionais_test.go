package app_test

import "testing"

// API-02: campos novos dos PUTs de configuração são opcionais. Um cliente com o corpo antigo (sem eles) não recebe 422
// e não zera o que está gravado; com eles, a gravação altera.

func TestConfigVendasCamposRetomarOpcionais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Config Retomar Opcional")
	cfg := c.do("GET", "/v1/vendas-config", nil).M()
	delete(cfg, "atualizado_em")
	cfg["retomar_ativo"], cfg["retomar_dias_sem_resposta"], cfg["retomar_antecedencia_dias"] = true, float64(15), float64(5)
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)

	// corpo antigo: sem os três campos; o texto muda, os retomar_* ficam como estavam
	antigo := c.do("GET", "/v1/vendas-config", nil).M()
	delete(antigo, "atualizado_em")
	delete(antigo, "retomar_ativo")
	delete(antigo, "retomar_dias_sem_resposta")
	delete(antigo, "retomar_antecedencia_dias")
	antigo["texto_introducao"] = "Sem os campos novos"
	r := c.do("PUT", "/v1/vendas-config", antigo)
	expect(t, r, 200)
	for _, m := range []map[string]any{r.M(), c.do("GET", "/v1/vendas-config", nil).M()} {
		if m["texto_introducao"] != "Sem os campos novos" || m["retomar_ativo"] != true ||
			m["retomar_dias_sem_resposta"] != float64(15) || m["retomar_antecedencia_dias"] != float64(5) {
			t.Fatalf("corpo sem retomar_* deveria manter os valores gravados: %v", m)
		}
	}

	// com os campos, a gravação altera
	novo := c.do("GET", "/v1/vendas-config", nil).M()
	delete(novo, "atualizado_em")
	novo["retomar_ativo"], novo["retomar_dias_sem_resposta"], novo["retomar_antecedencia_dias"] = false, float64(3), float64(0)
	expect(t, c.do("PUT", "/v1/vendas-config", novo), 200)
	m := c.do("GET", "/v1/vendas-config", nil).M()
	if m["retomar_ativo"] != false || m["retomar_dias_sem_resposta"] != float64(3) || m["retomar_antecedencia_dias"] != float64(0) {
		t.Fatalf("corpo com retomar_* deveria alterar: %v", m)
	}

	// empresa nova, corpo sem os campos: valem os padrões (desligado, 7 e 2)
	c2, _ := h.empresa("Config Retomar Padrao")
	p := c2.do("GET", "/v1/vendas-config", nil).M()
	delete(p, "atualizado_em")
	delete(p, "retomar_ativo")
	delete(p, "retomar_dias_sem_resposta")
	delete(p, "retomar_antecedencia_dias")
	expect(t, c2.do("PUT", "/v1/vendas-config", p), 200)
	m = c2.do("GET", "/v1/vendas-config", nil).M()
	if m["retomar_ativo"] != false || m["retomar_dias_sem_resposta"] != float64(7) || m["retomar_antecedencia_dias"] != float64(2) {
		t.Fatalf("sem valor gravado, os padrões: %v", m)
	}
}

func TestConfigEstoqueTransferenciaTransitoOpcional(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Config Transito Opcional")
	cfg := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	delete(cfg, "atualizado_em")
	cfg["transferencia_transito"] = true
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", cfg), 200)

	antigo := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	delete(antigo, "atualizado_em")
	delete(antigo, "transferencia_transito")
	antigo["estoque_negativo"] = false
	r := c.do("PUT", "/v1/estoque/configuracoes", antigo)
	expect(t, r, 200)
	for _, m := range []map[string]any{r.M(), c.do("GET", "/v1/estoque/configuracoes", nil).M()} {
		if m["estoque_negativo"] != false || m["transferencia_transito"] != true {
			t.Fatalf("corpo sem transferencia_transito deveria manter o valor gravado: %v", m)
		}
	}

	novo := c.do("GET", "/v1/estoque/configuracoes", nil).M()
	delete(novo, "atualizado_em")
	novo["transferencia_transito"] = false
	expect(t, c.do("PUT", "/v1/estoque/configuracoes", novo), 200)
	if c.do("GET", "/v1/estoque/configuracoes", nil).M()["transferencia_transito"] != false {
		t.Fatal("corpo com transferencia_transito deveria desligar")
	}

	// empresa nova sem valor gravado: desligado
	c2, _ := h.empresa("Config Transito Padrao")
	p := c2.do("GET", "/v1/estoque/configuracoes", nil).M()
	delete(p, "atualizado_em")
	delete(p, "transferencia_transito")
	expect(t, c2.do("PUT", "/v1/estoque/configuracoes", p), 200)
	if c2.do("GET", "/v1/estoque/configuracoes", nil).M()["transferencia_transito"] != false {
		t.Fatal("sem valor gravado, desligado")
	}
}
