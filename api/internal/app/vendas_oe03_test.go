package app_test

import (
	"strings"
	"testing"
)

// OE-03: margem no pedido (só para quem vê custo) e venda abaixo do custo (desligada por padrão; avisa ou bloqueia).
func TestVendaMargemEAbaixoDoCusto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Margem Vendas")
	x := montarVendas(t, c)
	b := x.b
	venda := func(cli *client, valor string, extra map[string]any) resp {
		item := map[string]any{"item_id": x.arroz, "quantidade": "2"}
		if valor != "" {
			item["valor_unit"] = valor
		}
		body := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{item}}
		for k, v := range extra {
			body[k] = v
		}
		return cli.do("POST", "/v1/vendas", body)
	}

	// padrão: nada de aviso nem bloqueio, mesmo vendendo abaixo do custo (12,00); margem e lucro para quem vê custo
	r := venda(c, "10,00", nil)
	expect(t, r, 201)
	v := r.M()
	if v["custo_visivel"] != true || v["aviso_abaixo_custo"] != nil && v["aviso_abaixo_custo"] != "" {
		t.Fatalf("padrão sem aviso: %v", v)
	}
	it := v["itens"].([]any)[0].(map[string]any)
	if v["lucro"] != "-4.00" || v["margem_pct"] != "-20.00" || it["abaixo_custo"] != true || it["lucro"] != "-4.00" {
		t.Fatalf("margem abaixo do custo: %v %v", v["lucro"], it)
	}
	r = venda(c, "15,60", nil) // preço da tabela: lucro 3,60 por unidade
	expect(t, r, 201)
	v = r.M()
	if v["lucro"] != "7.20" || v["margem_pct"] != "23.08" || v["itens"].([]any)[0].(map[string]any)["abaixo_custo"] != false {
		t.Fatalf("margem: %v %v", v["lucro"], v["margem_pct"])
	}

	// quem não tem relatorios.custos.ver não recebe custo, lucro nem margem
	var cfgV map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfgV)
	if cfgV["abaixo_custo"] != "nao" {
		t.Fatalf("padrão da configuração: %v", cfgV["abaixo_custo"])
	}
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vendedor OE03", "permissoes": []string{"vendas.vendas.ver", "vendas.vendas.criar", "vendas.vendas.editar", "cadastros.clientes.ver", "itens.produtos.ver", "vendas.auxiliares.ver"}})
	expect(t, g, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor", "email": "oe03.vendedor@nitrous.test", "lojas": []string{b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente", "email": "oe03.gerente@nitrous.test", "lojas": []string{b.loja}, "codigo_gerente": "4321", "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	u := login(t, h, "oe03.vendedor@nitrous.test", "senha-forte-123")
	r = u.do("GET", "/v1/vendas/"+v["id"].(string), nil)
	expect(t, r, 200)
	w := r.M()
	wi := w["itens"].([]any)[0].(map[string]any)
	if w["custo_visivel"] != false || w["custo_total"] != "" || w["lucro"] != "" || w["margem_pct"] != "" || wi["custo_unit"] != "" || wi["lucro"] != "" || wi["abaixo_custo"] != false {
		t.Fatalf("custo vazou para quem não vê: %v", w)
	}
	if strings.Contains(string(r.Body), "12.00") {
		t.Fatalf("o custo aparece no corpo: %s", r.Body)
	}

	// avisar: grava e avisa
	cfgV["abaixo_custo"] = "avisar"
	expect(t, c.do("PUT", "/v1/vendas-config", cfgV), 200)
	r = venda(u, "10,00", nil)
	expect(t, r, 201)
	if !strings.Contains(r.M()["aviso_abaixo_custo"].(string), "Arroz") {
		t.Fatalf("aviso: %v", r.M())
	}
	if strings.Contains(r.M()["aviso_abaixo_custo"].(string), "abaixo do custo") { // S-08: sem relatorios.custos.ver o texto é genérico
		t.Fatalf("o aviso revela o custo a quem não pode vê-lo: %v", r.M())
	}
	expect(t, venda(u, "15,60", nil), 201)

	// bloquear: o vendedor sem permissão é barrado; código de gerente ou permissão liberam
	cfgV["abaixo_custo"] = "bloquear"
	expect(t, c.do("PUT", "/v1/vendas-config", cfgV), 200)
	r = venda(u, "10,00", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "abaixo do mínimo permitido") {
		t.Fatalf("mensagem do bloqueio: %s", r.Body)
	}
	if strings.Contains(string(r.Body), "abaixo do custo") {
		t.Fatalf("a mensagem revela o custo a quem não tem relatorios.custos.ver: %s", r.Body)
	}
	expect(t, venda(u, "15,60", nil), 201)
	expect(t, venda(u, "10,00", map[string]any{"codigo_gerente": "0000"}), 422)
	r = venda(u, "10,00", map[string]any{"codigo_gerente": "4321"})
	expect(t, r, 201)
	liberada := r.M()["id"].(string)
	// editar sem mexer no preço não esbarra no bloqueio (a linha já era assim)
	expect(t, u.do("PUT", "/v1/vendas/"+liberada, map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": "só uma nota",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "10,00"}}}), 200)
	// quem tem a permissão específica vende sem código (o administrador tem tudo)
	expect(t, venda(c, "10,00", nil), 201)
	// desconto na linha conta como preço menor
	expect(t, venda(u, "", map[string]any{"desconto": "8,00"}), 422)
	// orçamento só avisa, mesmo no modo bloquear
	expect(t, u.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "10,00"}}}), 403)
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "10,00"}}})
	expect(t, r, 201)
	if av, _ := r.M()["aviso_abaixo_custo"].(string); !strings.Contains(av, "abaixo do custo") {
		t.Fatalf("orçamento avisa (com a permissão de custo o texto cita o custo): %v", r.M())
	}
}
