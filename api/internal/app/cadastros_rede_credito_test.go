package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CRED-02: matriz e filiais dividem o limite de crédito; cliente sem matriz segue como antes.

func novoCliente(t *testing.T, c *client, nome string, extra map[string]any) string {
	t.Helper()
	body := map[string]any{"tipo_pessoa": "PJ", "nome": nome, "razao_social": nome + " LTDA"}
	for k, v := range extra {
		body[k] = v
	}
	r := c.do("POST", "/v1/clientes", body)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestCreditoCompartilhadoNaRede(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Rede Credito")
	x := montarVendas(t, c)
	forma := formasPorTipo(t, c)

	matriz := novoCliente(t, c, "Rede Matriz", map[string]any{"limite_credito": "200.00"})
	f1 := novoCliente(t, c, "Rede Filial Um", map[string]any{"matriz_id": matriz})
	f2 := novoCliente(t, c, "Rede Filial Dois", map[string]any{"matriz_id": matriz})
	avulso := novoCliente(t, c, "Cliente Avulso", map[string]any{"limite_credito": "100.00"})

	vender := func(cli, valor string) resp {
		return c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cli, "data": "2026-11-08",
			"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": valor}},
			"parcelas": []map[string]any{{"vencimento": "2099-01-10", "valor": valor, "forma_id": forma["boleto"]}}})
	}
	ficha := func(id string) map[string]any { return c.do("GET", "/v1/clientes/"+id, nil).M() }

	// a filial sem limite próprio usa o da matriz; as duas filiais estouram juntas
	expect(t, vender(f1, "120,00"), 201)
	r := vender(f2, "90,00")
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "passa do limite de crédito (R$ 200,00)") {
		t.Fatalf("bloqueio pelo limite da matriz: %s", r.Body)
	}
	expect(t, vender(f2, "80,00"), 201) // fecha exatamente o limite da rede
	expect(t, vender(matriz, "1,00"), 409)

	// a ficha de qualquer um mostra o uso da rede inteira
	for _, id := range []string{matriz, f1, f2} {
		fi := ficha(id)
		rede, _ := fi["rede"].(map[string]any)
		if fi["limite_em_uso"] != "200.00" || rede == nil || rede["em_uso"] != "200.00" || rede["limite"] != "200.00" || rede["empresas"].(float64) != 3 || rede["matriz_id"] != matriz {
			t.Fatalf("ficha da rede %s: %v", id, fi)
		}
	}
	if rede := ficha(f1)["rede"].(map[string]any); rede["limite_da_rede"] != true || rede["matriz_nome"] != "Rede Matriz" {
		t.Fatalf("filial usa o limite da matriz: %v", rede)
	}
	if rede := ficha(matriz)["rede"].(map[string]any); rede["limite_da_rede"] != false {
		t.Fatalf("matriz usa o próprio limite: %v", rede)
	}
	if ficha(f1)["matriz_id"] != matriz || ficha(avulso)["rede"] != nil {
		t.Fatalf("vínculo: %v / %v", ficha(f1), ficha(avulso))
	}

	// cliente sem matriz: comportamento de sempre, sem ser afetado pela rede
	expect(t, vender(avulso, "100,00"), 201)
	expect(t, vender(avulso, "1,00"), 409)
	if fi := ficha(avulso); fi["limite_em_uso"] != "100.00" || fi["rede"] != nil {
		t.Fatalf("avulso: %v", fi)
	}

	// filial com limite próprio maior: vale o teto da matriz (sem sublimite por filial)
	f3 := novoCliente(t, c, "Rede Filial Tres", map[string]any{"matriz_id": matriz, "limite_credito": "500.00"})
	expect(t, vender(f3, "10,00"), 409)
	r = vender(f3, "10,00")
	if !strings.Contains(string(r.Body), "A rede Rede Matriz passa do limite de crédito (R$ 200,00)") {
		t.Fatalf("mensagem da rede: %s", r.Body)
	}
	if rede := ficha(f3)["rede"].(map[string]any); rede["limite"] != "200.00" || rede["limite_da_rede"] != true || rede["em_uso"] != "200.00" {
		t.Fatalf("filial com limite próprio: %v", rede)
	}
	// matriz sem limite: vale o da filial
	m2 := novoCliente(t, c, "Matriz Sem Limite", nil)
	f4 := novoCliente(t, c, "Filial Com Limite", map[string]any{"matriz_id": m2, "limite_credito": "50.00"})
	if rede := ficha(f4)["rede"].(map[string]any); rede["limite"] != "50.00" || rede["limite_da_rede"] != false {
		t.Fatalf("matriz sem limite: %v", rede)
	}

	// matriz com filiais vivas não pode ser excluída (nem em massa); sem filiais pode
	r = c.do("DELETE", "/v1/clientes/"+m2, nil)
	expect(t, r, 422)
	expect(t, c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{m2}, "acao": "excluir"}), 422)
	expect(t, c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{m2, f4}, "acao": "excluir"}), 200)

	// desligar da rede: volta ao próprio limite (nenhum) e a matriz deixa de contar a filial
	body := ficha(f1)
	for _, k := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido", "rede"} {
		delete(body, k)
	}
	body["matriz_id"] = ""
	expect(t, c.do("PUT", "/v1/clientes/"+f1, body), 200)
	if fi := ficha(f1); fi["rede"] != nil || fi["limite_em_uso"] != "120.00" {
		t.Fatalf("filial desligada: %v", fi)
	}
	if rede := ficha(matriz)["rede"].(map[string]any); rede["em_uso"] != "80.00" || rede["empresas"].(float64) != 3 {
		t.Fatalf("matriz sem a filial: %v", rede)
	}
}

func TestCreditoRedeRecusaCicloEOutraEmpresa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Rede Ciclo")
	outra, _ := h.empresa("Loja Rede Outra")

	matriz := novoCliente(t, c, "Matriz", nil)
	filial := novoCliente(t, c, "Filial", map[string]any{"matriz_id": matriz})
	solto := novoCliente(t, c, "Solto", nil)
	forn := c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor X"}).M()["id"].(string)

	atualizar := func(id, matrizID string) resp {
		body := c.do("GET", "/v1/clientes/"+id, nil).M()
		for _, k := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido", "rede"} {
			delete(body, k)
		}
		body["matriz_id"] = matrizID
		return c.do("PUT", "/v1/clientes/"+id, body)
	}
	expect(t, atualizar(matriz, matriz), 422)    // a si mesmo
	expect(t, atualizar(matriz, filial), 422)    // ciclo: a matriz virando filial da própria filial
	expect(t, atualizar(solto, filial), 422)     // a matriz não pode ter matriz
	expect(t, atualizar(matriz, solto), 422)     // quem já é matriz não vira filial
	expect(t, atualizar(solto, "não-é-id"), 422) // lixo
	expect(t, atualizar(solto, forn), 422)       // fornecedor não é matriz
	expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Filial de filial", "matriz_id": filial}), 422)
	r := outra.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Invasor", "matriz_id": matriz})
	expect(t, r, 422) // matriz de outra empresa não existe para esta
	if !strings.Contains(string(r.Body), "Matriz não encontrada") {
		t.Fatalf("matriz de outra empresa: %s", r.Body)
	}
	expect(t, atualizar(solto, matriz), 200)
}

// O MCP usa o mesmo service: matriz_id grava e a ficha traz o limite da rede.
func TestMCPCreditoRede(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP Rede")
	matriz := novoCliente(t, c, "Matriz MCP", map[string]any{"limite_credito": "300.00"})
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cliente", Arguments: map[string]any{"tipo_pessoa": "PJ", "nome": "Filial MCP", "matriz_id": matriz}})
	if res.IsError || !strings.Contains(textoMCP(res), `"matriz_id":"`+matriz+`"`) || !strings.Contains(textoMCP(res), `"limite":"300.00"`) {
		t.Fatalf("criar_cliente com matriz: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cliente", Arguments: map[string]any{"tipo_pessoa": "PJ", "nome": "Ciclo MCP", "matriz_id": "00000000-0000-0000-0000-000000000001"}})
	if !res.IsError {
		t.Fatalf("matriz inexistente devia ser recusada: %s", textoMCP(res))
	}
}
