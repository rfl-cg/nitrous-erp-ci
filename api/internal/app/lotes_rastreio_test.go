package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

// LOT-02: rastreabilidade do lote (recall). Compra → venda → devolução → perda do mesmo lote aparecem na ordem certa, com o fornecedor e a
// NF-e para trás e os clientes (inclusive o consumidor sem cadastro) para a frente; o custo some sem relatorios.custos.ver.
func TestLoteRastreio(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lote Rastreio")
	x := montarVendas(t, c)
	b := x.b
	forn := fornecedor(t, c, "04221987000125", "Atacado Lacteos")
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	p := produtoLote(t, c, b, "Iogurte rastreado", "0", nil)

	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": br.Hoje(), "situacao_id": sits[2]["id"], "nfe_numero": "9001",
		"itens": []map[string]any{{"item_id": p, "quantidade": "20", "custo_unit": "5,00", "lote": "r1", "validade": diaEm(60)}}, "forma_pagamento": "avista"}), 201)
	// um segundo lote do mesmo produto não pode aparecer no rastreio do R1
	expect(t, entradaLote(c, p, "7", "OUTRO", diaEm(90)), 201)

	r := vendaLote(c, x, p, "5", nil) // FEFO: sai do R1 (vence antes)
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	for _, conta := range contasDaOrigem(t, c, "receber", "venda", venda) {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+conta["id"].(string)+"/baixas", map[string]any{}), 200)
	}
	// consumidor: venda sem cliente cadastrado. A API de vendas exige o cliente; a venda sem ficha (cliente_id nulo, como a
	// importada de canal sem comprador) é simulada tirando o cliente depois.
	avulsa := vendaLote(c, x, p, "3", nil)
	expect(t, avulsa, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET cliente_id = NULL WHERE id = $1`, avulsa.M()["id"]); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "2"}}}), 201)
	var ms []map[string]any
	c.do("GET", "/v1/motivos-perda-estoque", nil).JSON(&ms)
	expect(t, c.do("POST", "/v1/ajustes-estoque/perdas", map[string]any{"motivo_id": ms[0]["id"], "itens": []map[string]any{{"item_id": p, "quantidade": "4", "lote_id": lotesDe(t, c, b.loja, p)["R1"]["id"]}}}), 201)

	lote := lotesDe(t, c, b.loja, p)["R1"]["id"].(string)
	r = c.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio", nil)
	expect(t, r, 200)
	var rt struct {
		Codigo   string
		Resumo   map[string]any
		Saldos   []map[string]any
		Eventos  []map[string]any
		Clientes []map[string]any
	}
	r.JSON(&rt)
	tipos := []string{}
	for _, e := range rt.Eventos {
		tipos = append(tipos, e["tipo"].(string))
	}
	if strings.Join(tipos, ",") != "compra,venda,venda,devolucao,perda" {
		t.Fatalf("ordem dos eventos: %v", tipos)
	}
	compra := rt.Eventos[0]
	if compra["sentido"] != "tras" || compra["contraparte"] != "Atacado Lacteos" || compra["nfe_numero"] != "9001" || compra["quantidade"] != "20" || compra["custo_unit"] == "" {
		t.Fatalf("a compra: %v", compra)
	}
	if rt.Eventos[1]["contraparte"] != "Mercado Serra" || rt.Eventos[2]["contraparte"] != "Consumidor" || rt.Eventos[3]["contraparte"] != "Mercado Serra" || rt.Eventos[3]["sentido"] != "frente" {
		t.Fatalf("clientes dos eventos: %v", rt.Eventos)
	}
	rs := rt.Resumo
	if rs["recebido"] != "20" || rs["vendido"] != "8" || rs["devolvido"] != "2" || rs["perdido"] != "4" || rs["saldo_atual"] != "10" || rs["clientes"].(float64) != 2 {
		t.Fatalf("resumo: %v", rs)
	}
	if len(rt.Saldos) != 1 || rt.Saldos[0]["saldo"] != "10" {
		t.Fatalf("saldo por loja: %v", rt.Saldos)
	}
	nomes := map[string]string{}
	for _, cl := range rt.Clientes {
		nomes[cl["nome"].(string)] = cl["com_cliente"].(string)
	}
	if len(nomes) != 2 || nomes["Mercado Serra"] != "3" || nomes["Consumidor"] != "3" {
		t.Fatalf("clientes afetados: %v", rt.Clientes)
	}

	// pelo produto e pelo código (sem diferenciar maiúsculas)
	r = c.do("GET", "/v1/lotes-estoque/rastreio?item_id="+p+"&codigo=r1", nil)
	expect(t, r, 200)
	if r.M()["id"] != lote {
		t.Fatalf("por código: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/lotes-estoque/rastreio?item_id="+p+"&codigo=NAOEXISTE", nil), 404)

	// lote sem saldo continua rastreável; a lista de lotes o acha com todos=true
	if n := c.do("GET", "/v1/lotes-estoque?loja_id="+b.loja+"&item_id="+p+"&todos=true", nil).M()["total"].(float64); n != 2 {
		t.Fatalf("todos: %v", n)
	}

	// exportação: CSV «;» com os dois clientes, PDF e formato inválido
	r = c.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio/clientes?formato=csv", nil)
	expect(t, r, 200)
	csv := string(r.Body)
	if !strings.Contains(csv, "Cliente;Telefone;E-mail;Venda") || !strings.Contains(csv, "Consumidor") || !strings.Contains(csv, "Mercado Serra") {
		t.Fatalf("csv: %s", csv)
	}
	r = c.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio/clientes?formato=pdf", nil)
	expect(t, r, 200)
	if !strings.HasPrefix(string(r.Body), "%PDF") {
		t.Fatal("pdf inválido")
	}
	expect(t, c.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio/clientes?formato=doc", nil), 422)

	// «Avisar clientes» só prepara o público salvo, sem enviar nada
	r = c.do("POST", "/v1/marketing/publicos", map[string]any{"nome": "Recall R1", "combinar": "e", "condicoes": []map[string]any{{"tipo": "lote", "id": lote}}})
	expect(t, r, 200)
	r = c.do("POST", "/v1/marketing/publicos/contar", map[string]any{"combinar": "e", "condicoes": []map[string]any{{"tipo": "lote", "id": lote}}})
	expect(t, r, 200)
	if r.M()["atendem"].(float64) != 1 { // só o cliente cadastrado; o consumidor não tem ficha
		t.Fatalf("público do lote: %s", r.Body)
	}

	// MCP: mesmo service; sem custos o valor vem vazio (S-08)
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "rastrear_lote", Arguments: map[string]any{"produto_id": p, "codigo": "R1"}})
	if err != nil || res.IsError {
		t.Fatalf("rastrear_lote: %v %v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, `"tipo":"compra"`) || !strings.Contains(txt, `"Consumidor"`) || strings.Contains(txt, `"custo_unit":"5.00"`) {
		t.Fatalf("rastrear_lote: %s", txt)
	}
}

// Tabelas lidas: uma empresa não rastreia o lote da outra.
func TestIsolamentoLoteRastreio(t *testing.T) {
	h := setup(t)
	ca, _ := h.empresa("Mercado Rastreio A")
	xa := montarVendas(t, ca)
	cb, _ := h.empresa("Mercado Rastreio B")
	montarVendas(t, cb)
	pa := produtoLote(t, ca, xa.b, "Iogurte A", "0", nil)
	expect(t, entradaLote(ca, pa, "10", "A1", diaEm(10)), 201)
	lote := lotesDe(t, ca, xa.b.loja, pa)["A1"]["id"].(string)
	expect(t, ca.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio", nil), 200)
	expect(t, cb.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio", nil), 404)
	expect(t, cb.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio/clientes?formato=csv", nil), 404)
	expect(t, cb.do("GET", "/v1/lotes-estoque/rastreio?item_id="+pa+"&codigo=A1", nil), 404)
}

// Devolução total: quem devolveu tudo não está mais com o lote, nem na lista exportada nem no público de Marketing (mesma conta nos dois).
// A transferência mostra a outra loja como contraparte.
func TestLoteRastreioDevolucaoTotalETransferencia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Lote Rastreio Devolucao")
	x := montarVendas(t, c)
	b := x.b
	p := produtoLote(t, c, b, "Leite rastreado", "0", nil)
	expect(t, entradaLote(c, p, "20", "D1", diaEm(30)), 201)
	lote := lotesDe(t, c, b.loja, p)["D1"]["id"].(string)

	r := vendaLote(c, x, p, "4", nil)
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	for _, conta := range contasDaOrigem(t, c, "receber", "venda", venda) {
		expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+conta["id"].(string)+"/baixas", map[string]any{}), 200)
	}
	condicoes := []map[string]any{{"tipo": "lote", "id": lote}}
	contar := func() float64 {
		r := c.do("POST", "/v1/marketing/publicos/contar", map[string]any{"combinar": "e", "condicoes": condicoes})
		expect(t, r, 200)
		return r.M()["atendem"].(float64)
	}
	if n := contar(); n != 1 {
		t.Fatalf("antes da devolução: %v", n)
	}
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "4"}}}), 201)

	r = c.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio", nil)
	expect(t, r, 200)
	if cl := r.M()["clientes"].([]any); len(cl) != 0 || r.M()["resumo"].(map[string]any)["clientes"].(float64) != 0 {
		t.Fatalf("devolveu tudo, não está mais com o cliente: %s", r.Body)
	}
	if n := contar(); n != 0 {
		t.Fatalf("o público segue a mesma conta do rastreio: %v", n)
	}
	r = c.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio/clientes?formato=csv", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "Mercado Serra") {
		t.Fatalf("a lista exportada não leva quem devolveu tudo: %s", r.Body)
	}

	// transferência: cada ponta mostra a outra loja
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Filial Recall"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": filial, "itens": []map[string]any{{"item_id": p, "quantidade": "5"}}}), 201)
	r = c.do("GET", "/v1/lotes-estoque/"+lote+"/rastreio", nil)
	expect(t, r, 200)
	var rt struct{ Eventos []map[string]any }
	r.JSON(&rt)
	var saida, entrada map[string]any
	for _, e := range rt.Eventos {
		switch e["tipo"] {
		case "transferencia_saida":
			saida = e
		case "transferencia_entrada":
			entrada = e
		}
	}
	if saida == nil || entrada == nil || saida["contraparte"] != "Loja Filial Recall" || entrada["contraparte"] == "Loja Filial Recall" || entrada["loja_nome"] != "Loja Filial Recall" {
		t.Fatalf("transferência: %v", rt.Eventos)
	}
}
