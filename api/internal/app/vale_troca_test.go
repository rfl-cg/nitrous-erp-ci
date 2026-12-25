package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// VALE-02: comprovante do vale e venda nova aberta a partir da troca.
func TestValeComprovanteEVendaDaTroca(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Vale Troca")
	x := montarVendas(t, c)
	v := vendaArroz(t, c, x, "3", nil) // 3 × 15,60: três devoluções de 1 (a quarta unidade não existe; o teto é a quantidade vendida)
	troca := func(tipo, destino string) map[string]any {
		t.Helper()
		r := c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v["id"], "tipo": tipo, "destino": destino,
			"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
		expect(t, r, 201)
		return r.M()
	}
	est := troca("devolucao", "estorno")
	expect(t, c.do("POST", "/v1/devolucoes/"+est["id"].(string)+"/venda-nova", nil), 409) // sem vale, sem crédito

	d := troca("troca", "")
	vale, id := d["vale_codigo"].(string), d["id"].(string)

	// venda nova: rascunho do mesmo cliente, com o vale ligado e sem gastar o saldo
	r := c.do("POST", "/v1/devolucoes/"+id+"/venda-nova", nil)
	expect(t, r, 200)
	p := r.M()
	parcelas := p["parcelas"].([]any)
	if p["cliente_id"] != x.cliente || p["etapa"] != "venda" || len(p["itens"].([]any)) != 0 || len(parcelas) != 1 ||
		parcelas[0].(map[string]any)["vale_codigo"] != vale {
		t.Fatalf("venda da troca: %s", r.Body)
	}
	sit := p["situacao"].(map[string]any)
	if sit["lanca_estoque"] == true || sit["lanca_financeiro"] == true {
		t.Fatalf("o rascunho não pode baixar estoque nem lançar no financeiro: %s", r.Body)
	}
	// idempotente: a segunda chamada devolve o mesmo rascunho
	r2 := c.do("POST", "/v1/devolucoes/"+id+"/venda-nova", nil)
	expect(t, r2, 200)
	if r2.M()["id"] != p["id"] {
		t.Fatalf("a segunda chamada criou outra venda: %s", r2.Body)
	}
	// o saldo do vale segue inteiro (só a venda confirmada gasta)
	r = c.do("GET", "/v1/vales-compra/codigo/"+vale, nil)
	expect(t, r, 200)
	if r.M()["saldo"] != "15.60" || len(r.M()["movimentos"].([]any)) != 1 {
		t.Fatalf("o rascunho não pode gastar o vale: %s", r.Body)
	}
	// o rascunho existe como venda comum
	expect(t, c.do("GET", "/v1/vendas/"+p["id"].(string), nil), 200)

	// comprovante: código, valor, cliente, validade e QR
	r = c.do("GET", "/v1/vales-compra/"+r.M()["id"].(string)+"/comprovante", nil)
	expect(t, r, 200)
	cp := r.M()
	if cp["codigo"] != vale || cp["valor_inicial"] != "15.60" || cp["cliente_nome"] == "" || cp["validade"] == "" || !strings.Contains(cp["qr_svg"].(string), "<svg") || cp["empresa"] == "" {
		t.Fatalf("comprovante: %s", r.Body)
	}
	av := c.do("POST", "/v1/vales-compra", map[string]any{"valor": "10,00"})
	expect(t, av, 201)
	r = c.do("GET", "/v1/vales-compra/"+av.M()["id"].(string)+"/comprovante", nil)
	expect(t, r, 200)
	if r.M()["cliente_nome"] != "" || r.M()["origem"] != "avulso" {
		t.Fatalf("comprovante do vale avulso: %s", r.Body)
	}

	// MCP: só leitura
	s := h.sessaoMCPNome(t, c, "Agente vale", "mcp:read")
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "documento_vale", Arguments: map[string]any{"codigo": vale}})
	if res.IsError || !strings.Contains(textoMCP(res), `"codigo":"`+vale+`"`) {
		t.Fatalf("documento_vale: %v", res.Content)
	}

	// outra empresa não enxerga nada disso
	c2, _ := h.empresa("Loja Vale Troca Outra")
	expect(t, c2.do("GET", "/v1/vales-compra/"+av.M()["id"].(string)+"/comprovante", nil), 404)
	expect(t, c2.do("POST", "/v1/devolucoes/"+id+"/venda-nova", nil), 404)

	// rascunho excluído: a troca abre uma venda nova (a excluída não conta)
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []any{p["id"]}}), 200)
	r = c.do("POST", "/v1/devolucoes/"+id+"/venda-nova", nil)
	expect(t, r, 200)
	if r.M()["id"] == p["id"] || r.M()["cliente_id"] != x.cliente {
		t.Fatalf("depois de excluir, a troca deveria abrir outra venda: %s", r.Body)
	}
	r2 = c.do("POST", "/v1/devolucoes/"+id+"/venda-nova", nil)
	if r2.M()["id"] != r.M()["id"] {
		t.Fatalf("a nova venda também é idempotente: %s", r2.Body)
	}

	// vale cancelado: sem rascunho aberto, não há mais crédito para abrir venda
	d2 := troca("troca", "")
	expect(t, c.do("POST", "/v1/vales-compra/"+d2["vale_id"].(string)+"/cancelar", nil), 200)
	expect(t, c.do("POST", "/v1/devolucoes/"+d2["id"].(string)+"/venda-nova", nil), 409)
}
