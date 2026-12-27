package app_test

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestConfigGeraisDocumentosEPaginacao(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Gerais A")
	b, _ := h.empresa("Gerais B")
	cfg := map[string]any{"registros_por_pagina": 30, "bloquear_documento_repetido": false}
	expect(t, a.do("PUT", "/v1/configuracoes/gerais", cfg), 200)
	expect(t, a.do("POST", "/v1/clientes", clientePJ("11222333000181", "Primeiro")), 201)
	expect(t, a.do("POST", "/v1/clientes", clientePJ("11222333000181", "Segundo")), 201)
	expect(t, b.do("POST", "/v1/clientes", clientePJ("11222333000181", "Primeiro")), 201)
	expect(t, b.do("POST", "/v1/clientes", clientePJ("11222333000181", "Segundo")), 422)
	var page struct {
		PerPage int `json:"per_page"`
	}
	a.do("GET", "/v1/clientes", nil).JSON(&page)
	if page.PerPage != 30 {
		t.Fatalf("página: %d", page.PerPage)
	}
	c := a.do("GET", "/v1/vendas", nil)
	expect(t, c, 200)
	c.JSON(&page)
	if page.PerPage != 30 {
		t.Fatalf("paginação de vendas: %d", page.PerPage)
	}
	cfg["bloquear_documento_repetido"] = true
	r := a.do("PUT", "/v1/configuracoes/gerais", cfg)
	if r.Status == 200 {
		t.Fatal("aceitou bloquear documentos duplicados")
	}
	var config struct {
		Bloquear  bool `json:"bloquear_documento_repetido"`
		Registros int  `json:"registros_por_pagina"`
	}
	b.do("GET", "/v1/configuracoes/gerais", nil).JSON(&config)
	if !config.Bloquear || config.Registros != 20 {
		t.Fatalf("isolamento: %+v", config)
	}
}
func TestIsolamentoConfigGerais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Config RLS")
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 40, "bloquear_documento_repetido": true}), 200)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM tenant_config`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d %v", n, err)
	}
}

func TestConfigGeraisKitProprioEEstorno(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Kit próprio")
	x := montarVendas(t, c)
	in := produto(x.b, "Kit próprio", map[string]any{"possui_composicao": true, "estoque_proprio_kit": true, "componentes": []map[string]any{{"item_id": x.copo, "quantidade": "12"}}})
	expect(t, c.do("PUT", "/v1/produtos/"+x.kit, in), 200)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.kit, "quantidade": "1", "valor_unit": "99.90"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if saldo(t, c, x.b.loja, x.kit) != "7" || saldo(t, c, x.b.loja, x.copo) != "8" {
		t.Fatal("não baixou só o kit")
	}
	in["estoque_proprio_kit"] = false
	// A edição não pode redefinir saldo enquanto testamos o histórico.
	in["lojas"] = []map[string]any{{"loja_id": x.b.loja, "atual": "7"}}
	expect(t, c.do("PUT", "/v1/produtos/"+x.kit, in), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]}), 200)
	if saldo(t, c, x.b.loja, x.kit) != "8" || saldo(t, c, x.b.loja, x.copo) != "8" {
		t.Fatal("estorno não usou a baixa original")
	}
}

func TestConfigGeraisMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Gerais MCP")
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", map[string]any{
		"registros_por_pagina": 20, "bloquear_documento_repetido": true, "casas_quantidades": 0, "casas_valores": 6,
	}), 200)
	session := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	// O MCP só consulta: não há ferramenta de escrita das configurações gerais.
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "obter_config_gerais", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("MCP consulta: %v %+v", err, res)
	}
	config, ok := res.StructuredContent.(map[string]any)
	if !ok || config["casas_quantidades"] != float64(0) || config["casas_valores"] != float64(6) {
		t.Fatalf("MCP configuração de precisão: %#v", res.StructuredContent)
	}
	if _, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "salvar_config_gerais", Arguments: map[string]any{"registros_por_pagina": 40}}); err == nil {
		t.Fatal("salvar_config_gerais não deveria existir")
	}
}

func TestConfigGeraisCasasDecimais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Precisao")
	x := montarVendas(t, c)
	cfg := map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": true, "casas_quantidades": 0, "casas_valores": 6}
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", cfg), 200)
	item := map[string]any{"item_id": x.arroz, "quantidade": "1.5", "valor_unit": "10.123456"}
	venda := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{item}}
	expect(t, c.do("POST", "/v1/vendas", venda), 422)
	cfg["casas_quantidades"] = 4
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", cfg), 200)
	item["quantidade"] = "1.2345"
	item["valor_unit"] = "10.1234567"
	expect(t, c.do("POST", "/v1/vendas", venda), 422)
	item["valor_unit"] = "10.123456"
	r := c.do("POST", "/v1/vendas", venda)
	expect(t, r, 201)
	if got := r.M()["total"]; got != "12.50" {
		t.Fatalf("total da venda: %v", got)
	}
	var linhas struct {
		Itens []struct {
			Quantidade string `json:"quantidade"`
			ValorUnit  string `json:"valor_unit"`
		} `json:"itens"`
	}
	c.do("GET", "/v1/vendas/"+r.M()["id"].(string), nil).JSON(&linhas)
	if len(linhas.Itens) != 1 || linhas.Itens[0].Quantidade != "1.2345" || linhas.Itens[0].ValorUnit != "10.123456" {
		t.Fatalf("precisão da linha: %+v", linhas.Itens)
	}
	expect(t, c.do("POST", "/v1/produtos", produto(x.b, "Custo preciso", map[string]any{"custo": "10.1234567"})), 422)
	p := c.do("POST", "/v1/produtos", produto(x.b, "Custo preciso", map[string]any{"custo": "10.123456"}))
	expect(t, p, 201)
	if got := p.M()["custo"]; got != "10.123456" {
		t.Fatalf("custo do produto: %v", got)
	}
	forn := fornecedor(t, c, "04221987000125", "Fornecedor Precisao")
	compraItem := map[string]any{"item_id": x.arroz, "quantidade": "1.2345", "custo_unit": "10.123456"}
	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-08", "itens": []map[string]any{compraItem}}
	r = c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	if got := r.M()["total"]; got != "12.50" {
		t.Fatalf("total da compra: %v", got)
	}
	compraItem["quantidade"] = "1.23456"
	expect(t, c.do("POST", "/v1/compras-produtos", compra), 422)

	ajusteItem := map[string]any{"item_id": x.arroz, "quantidade": "0.00001"}
	ajuste := map[string]any{"tipo": "entrada", "itens": []map[string]any{ajusteItem}}
	expect(t, c.do("POST", "/v1/ajustes-estoque", ajuste), 422)
	ajusteItem["quantidade"] = "0.0001"
	expect(t, c.do("POST", "/v1/ajustes-estoque", ajuste), 201)

	fin := montarFin(t, c)
	erroFinanceiroCampo(t, c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"valor": "0.005"})), "valor")

}

func TestDevolucaoParcialComCasasConfiguradas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Devolucao Precisao")
	x := montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": true, "casas_quantidades": 5, "casas_valores": 6}), 200)
	v := vendaArroz(t, c, x, "1.23456", map[string]any{"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1.23456", "valor_unit": "10.123456"}}})
	if v["total"] != "12.50" {
		t.Fatalf("total da venda: %v", v["total"])
	}
	devolver := func(qtd string) resp {
		return c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v["id"], "tipo": "devolucao", "destino": "estorno",
			"itens": []map[string]any{{"ordem": 1, "quantidade": qtd}}})
	}
	expect(t, devolver("0.734561"), 422) // casas demais
	r := devolver("0.73456")
	expect(t, r, 201)
	r2 := devolver("0.5")
	expect(t, r2, 201)
	if a, b := r.M()["valor"], r2.M()["valor"]; a != "7.44" || b != "5.06" {
		t.Fatalf("totais das devoluções: %v + %v", a, b)
	}
}
