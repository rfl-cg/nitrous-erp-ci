package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDevolucaoKitPreservaBaixaPorLinha(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Kit")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{
		{"item_id": x.kit, "quantidade": "2", "valor_unit": "10"}, {"item_id": x.copo, "quantidade": "1", "valor_unit": "1"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	// Troca componente e quantidade no cadastro, depois até remove a classificação de kit.
	kit := produto(x.b, "Kit alterado", map[string]any{"possui_composicao": true, "componentes": []map[string]any{{"item_id": x.arroz, "quantidade": "3"}}})
	expect(t, c.do("PUT", "/v1/produtos/"+x.kit, kit), 200)
	// Uma edição de observação da venda travada deve preservar o histórico da linha.
	expect(t, c.do("PUT", "/v1/vendas/"+id, map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "observacoes": "Conferida", "itens": []map[string]any{{"item_id": x.kit, "quantidade": "2"}}}), 200)
	for passo := 0; passo < 2; passo++ {
		if passo == 1 {
			kit["possui_composicao"], kit["componentes"] = false, []any{}
			expect(t, c.do("PUT", "/v1/produtos/"+x.kit, kit), 200)
		}
		r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": id, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
		expect(t, r, 201)
		quer := []string{"-5", "7"}[passo] // 8 − 24 − 1 + 12 (+12)
		if saldo(t, c, x.b.loja, x.copo) != quer || saldo(t, c, x.b.loja, x.arroz) != "8" {
			t.Fatalf("devolução %d deve repor os copos originalmente baixados", passo+1)
		}
	}
}

func TestDevolucaoRateioFechaCentavos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Centavos")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "desconto": "0,01", "frete": "5",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "valor_unit": "0,005"}, {"item_id": x.copo, "quantidade": "1", "valor_unit": "0,01"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	// R$ 0,02 − 0,01 = 0,01 devolvível, frete não volta. Faz devoluções parciais e em ordem inversa.
	for _, it := range []map[string]any{{"ordem": 2, "quantidade": "1"}, {"ordem": 1, "quantidade": "1"}, {"ordem": 1, "quantidade": "1"}} {
		expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": id, "tipo": "devolucao", "destino": "estorno", "itens": []any{it}}), 201)
	}
	r = c.do("GET", "/v1/devolucoes/venda?numero=1", nil)
	expect(t, r, 200)
	if r.M()["ja_devolvido"] != "0.01" {
		t.Fatalf("resíduo do rateio deve fechar em R$ 0,01: %s", r.Body)
	}
}

func TestMCPDevolucaoExigeItens(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao MCP Vazio")
	x := montarVendas(t, c)
	v := vendaArroz(t, c, x, "1", nil)
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "registrar_devolucao", Arguments: map[string]any{"pedido_id": v["id"], "tipo": "devolucao", "destino": "vale", "itens": []any{}}})
	if err != nil {
		t.Fatal(err)
	}
	texto := textoMCP(res)
	// o teto de baixo do esquema (SEG-40) recusa a lista vazia antes do service
	if !res.IsError || !strings.Contains(texto, "/properties/itens") || !strings.Contains(texto, "minItems") {
		t.Fatalf("MCP deve rejeitar devolução vazia: %s", texto)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM devolucoes`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("devolução vazia persistida: %d", n)
	}
}

// Estorno e devolução da venda seguem o que foi baixado, não o cadastro atual do kit (mesma regra da OS).
func TestVendaKitEstornoEDevolucaoSemHistorico(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Revisao Kit Venda")
	x := montarVendas(t, c)
	criar := func() string {
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09",
			"itens": []map[string]any{{"item_id": x.kit, "quantidade": "1", "valor_unit": "10"}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	compor := func(item string, qtd int) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_componentes SET componente_id = $2, quantidade = $3 WHERE item_id = $1`, x.kit, item, qtd); err != nil {
			t.Fatal(err)
		}
	}
	semHistorico := func(id string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedido_itens SET estoque_baixado = NULL WHERE pedido_id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	confere := func(copos, arroz string) {
		t.Helper()
		if cs, a := saldo(t, c, x.b.loja, x.copo), saldo(t, c, x.b.loja, x.arroz); cs != copos || a != arroz {
			t.Fatalf("saldos copos=%s arroz=%s (esperado %s/%s)", cs, a, copos, arroz)
		}
	}
	// 1) Cancelar depois de mudar o kit devolve os 12 copos baixados, mesmo sem o histórico por linha.
	id := criar()
	confere("-4", "8")
	compor(x.arroz, 2)
	semHistorico(id)
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	confere("8", "8")
	// 2) Venda antiga sem histórico e kit igual: a devolução confere com os movimentos e devolve.
	id = criar() // kit = 2 arrozes
	confere("8", "6")
	semHistorico(id)
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": id, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	confere("8", "8")
	// 3) Venda antiga sem histórico e kit alterado depois: recusa em vez de devolver o item errado.
	id = criar()
	confere("8", "6")
	semHistorico(id)
	compor(x.copo, 12)
	r := c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": id, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	expect(t, r, 409)
	confere("8", "6")
}
