package app_test

import (
	"strings"
	"testing"
)

// ROB-64: o formulário da venda decide mostrar o campo «Código de gerente» pelo `code` do erro (`problem.type`), não pela frase.
// Aqui o `code` e a frase de sempre saem juntos: no HTTP (`type`) e nas ferramentas MCP que gravam o pedido (a frase).

// tipoDoErro lê o `type` do Problem de uma resposta de erro HTTP.
func tipoDoErro(r resp) string { s, _ := r.M()["type"].(string); return s }

func TestVendaLimiteDeCreditoTemCodigo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Rob64 Limite")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)
	cliente := novoCliente(t, c, "Cliente Limite", map[string]any{"limite_credito": "200.00"})
	corpo := func(valor string) map[string]any {
		return map[string]any{"cliente_id": cliente, "data": "2026-11-08",
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": valor}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-10", "valor": valor, "forma_id": forma["boleto"]}}}
	}

	r := c.do("POST", "/v1/vendas", corpo("300,00"))
	expect(t, r, 409)
	if tipoDoErro(r) != "/problemas/limite-credito" || !strings.Contains(string(r.Body), "O cliente excede o limite de crédito (R$ 200,00)") {
		t.Fatalf("limite excedido no HTTP: %s", r.Body)
	}

	a, _ := novoAgente(t, h, c, "Agente limite")
	res := a.chama("criar_venda", corpo("300,00"))
	if !res.IsError || !strings.Contains(textoMCP(res), "O cliente excede o limite de crédito (R$ 200,00)") {
		t.Fatalf("limite excedido no MCP: IsError=%v %s", res.IsError, textoMCP(res))
	}
	expect(t, c.do("POST", "/v1/vendas", corpo("150,00")), 201) // dentro do limite: nada muda
}

func TestVendaAbaixoDoCustoECodigoDeGerenteTemCodigo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Rob64 Gerente")
	x := montarVendas(t, c)
	vend := grupoGanha(t, c, "Vendedor", "config.chaves_api")
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor Rob", "email": "rob64.vendedor@nitrous.test", "lojas": []string{x.b.loja},
		"desconto_max_pct": "5", "acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}}), 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Gerente Rob", "email": "rob64.gerente@nitrous.test", "lojas": []string{x.b.loja},
		"codigo_gerente": "4321", "acesso": map[string]any{"permitir": false}}), 201)
	u := login(t, h, "rob64.vendedor@nitrous.test", "vendedor-123")
	var cfg map[string]any
	c.do("GET", "/v1/vendas-config", nil).JSON(&cfg)
	cfg["abaixo_custo"] = "bloquear"
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)
	venda := func(valor, desconto, codigo string) map[string]any {
		item := map[string]any{"item_id": x.arroz, "quantidade": "2", "valor_unit": valor}
		if desconto != "" {
			item["desconto"], item["desconto_tipo"] = desconto, "percentual"
		}
		m := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{item}}
		if codigo != "" {
			m["codigo_gerente"] = codigo
		}
		return m
	}

	// abaixo do custo, sem código: abaixo-custo, com a frase genérica de quem não vê o custo
	r := u.do("POST", "/v1/vendas", venda("10,00", "", ""))
	expect(t, r, 422)
	if tipoDoErro(r) != "/problemas/abaixo-custo" || !strings.Contains(string(r.Body), "Preço abaixo do mínimo permitido. Solicite o código de gerente.") || !strings.Contains(string(r.Body), "itens.0.valor_unit") {
		t.Fatalf("abaixo do custo no HTTP: %s", r.Body)
	}
	// código que não vale: codigo-gerente-exigido, com o campo codigo_gerente
	r = u.do("POST", "/v1/vendas", venda("10,00", "", "0000"))
	expect(t, r, 422)
	if tipoDoErro(r) != "/problemas/codigo-gerente-exigido" || !strings.Contains(string(r.Body), "body.codigo_gerente") || !strings.Contains(string(r.Body), "Código de gerente inválido.") {
		t.Fatalf("código inválido no HTTP: %s", r.Body)
	}
	// desconto acima da alçada do vendedor (5%): codigo-gerente-exigido, com a frase de sempre
	r = u.do("POST", "/v1/vendas", venda("15,60", "20", ""))
	expect(t, r, 422)
	if tipoDoErro(r) != "/problemas/codigo-gerente-exigido" || !strings.Contains(string(r.Body), "acima do seu limite (5.00%). Solicite o código de gerente.") {
		t.Fatalf("desconto acima da alçada no HTTP: %s", r.Body)
	}
	// com o código do gerente passa, como antes
	expect(t, u.do("POST", "/v1/vendas", venda("10,00", "", "4321")), 201)
	// erro que não é do código de gerente segue sem código
	r = u.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{}})
	if r.Status < 400 || strings.HasPrefix(tipoDoErro(r), "/problemas/abaixo-custo") || strings.HasPrefix(tipoDoErro(r), "/problemas/codigo-gerente") {
		t.Fatalf("erro alheio ao código de gerente: %d %s", r.Status, r.Body)
	}

	// as ferramentas MCP que gravam o pedido dizem a mesma frase (a chave de API não aceita código de gerente)
	a, _ := novoAgente(t, h, u, "Agente Rob64", "mcp:write")
	res := a.chama("criar_venda", venda("10,00", "", ""))
	if !res.IsError || !strings.Contains(textoMCP(res), "Preço abaixo do mínimo permitido. (a chave de API não aceita código de gerente).") {
		t.Fatalf("criar_venda abaixo do custo no MCP: IsError=%v %s", res.IsError, textoMCP(res))
	}
	res = a.chama("criar_venda", venda("15,60", "20", ""))
	if !res.IsError || !strings.Contains(textoMCP(res), "acima do seu limite (5.00%). (a chave de API não aceita código de gerente).") {
		t.Fatalf("criar_venda com desconto acima da alçada no MCP: IsError=%v %s", res.IsError, textoMCP(res))
	}

	// gerar venda de um orçamento abaixo do custo: abaixo-custo no campo codigo_gerente (HTTP e MCP)
	orc := func() string {
		m := venda("10,00", "", "")
		r := c.do("POST", "/v1/orcamentos", m) // a dona tem a permissão de abaixo do custo: o orçamento só avisa
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	r = u.do("POST", "/v1/orcamentos/"+orc()+"/gerar-venda", map[string]any{})
	expect(t, r, 422)
	if tipoDoErro(r) != "/problemas/abaixo-custo" || !strings.Contains(string(r.Body), "Preço abaixo do mínimo permitido (Arroz 5 kg). Solicite o código de gerente.") {
		t.Fatalf("gerar venda abaixo do custo no HTTP: %s", r.Body)
	}
	r = u.do("POST", "/v1/orcamentos/"+orc()+"/gerar-venda", map[string]any{"codigo_gerente": "0000"})
	expect(t, r, 422)
	if tipoDoErro(r) != "/problemas/codigo-gerente-exigido" || !strings.Contains(string(r.Body), "Código de gerente inválido.") {
		t.Fatalf("gerar venda com código inválido no HTTP: %s", r.Body)
	}
	res = a.chama("gerar_venda", map[string]any{"orcamento_id": orc()})
	if !res.IsError || !strings.Contains(textoMCP(res), "Preço abaixo do mínimo permitido (Arroz 5 kg). (a chave de API não aceita código de gerente).") {
		t.Fatalf("gerar_venda abaixo do custo no MCP: IsError=%v %s", res.IsError, textoMCP(res))
	}
}
