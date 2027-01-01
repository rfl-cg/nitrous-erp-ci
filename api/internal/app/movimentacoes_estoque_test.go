package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestListarMovimentacoesEstoque(t *testing.T) {
	h := setup(t)
	cA, _ := h.empresa("MovA")
	bA := carregarBase(t, cA)
	cB, _ := h.empresa("MovB")

	rFilial := cA.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Mov"})
	expect(t, rFilial, 201)
	filialID := rFilial.M()["id"].(string)

	p := cA.do("POST", "/v1/produtos", produto(bA, "Arroz Integral 1kg", map[string]any{
		"codigo": "ARR-01",
	}))
	expect(t, p, 201)
	pid := p.M()["id"].(string)

	expect(t, cA.do("POST", "/v1/ajustes-estoque", map[string]any{
		"tipo": "entrada", "observacoes": "Reposição manual",
		"itens": []map[string]any{{"item_id": pid, "quantidade": "10"}},
	}), 201)
	expect(t, cA.do("POST", "/v1/ajustes-estoque", map[string]any{
		"tipo": "saida", "observacoes": "Avaria na prateleira",
		"itens": []map[string]any{{"item_id": pid, "quantidade": "2"}},
	}), 201)

	// HTTP: todas na loja principal (8 inicial + 10 entrada - 2 saída = 16)
	r := cA.do("GET", "/v1/movimentacoes-estoque?loja_id="+bA.loja, nil)
	expect(t, r, 200)
	if tot := int(r.M()["total"].(float64)); tot != 3 {
		t.Fatalf("esperava 3 movimentações na loja principal, veio %d", tot)
	}
	itens := r.M()["items"].([]any)
	primeiro := itens[0].(map[string]any)
	if primeiro["tipo"] != "saida" || primeiro["quantidade"] != "2" || primeiro["saldo_apos"] != "16" {
		t.Fatalf("ordem mais recente primeiro incorreta: %+v", primeiro)
	}
	if primeiro["custo_unit"] == nil || primeiro["custo_total"] == nil {
		t.Fatalf("admin deveria ver custo_unit e custo_total: %+v", primeiro)
	}

	// Filtro por loja sem movimentação devolve vazio
	rFil := cA.do("GET", "/v1/movimentacoes-estoque?loja_id="+filialID, nil)
	expect(t, rFil, 200)
	if tot := int(rFil.M()["total"].(float64)); tot != 0 {
		t.Fatalf("filial sem movimento deveria ter 0 linhas, veio %d", tot)
	}

	// Paginação (3 linhas em páginas de 2 → 2 na pág. 1, 1 na pág. 2)
	rPag1 := cA.do("GET", "/v1/movimentacoes-estoque?loja_id="+bA.loja+"&page=1&per_page=2", nil)
	expect(t, rPag1, 200)
	if len(rPag1.M()["items"].([]any)) != 2 || int(rPag1.M()["total"].(float64)) != 3 {
		t.Fatalf("página 1 esperada com 2 de 3 itens: %+v", rPag1.M())
	}
	rPag2 := cA.do("GET", "/v1/movimentacoes-estoque?loja_id="+bA.loja+"&page=2&per_page=2", nil)
	expect(t, rPag2, 200)
	if len(rPag2.M()["items"].([]any)) != 1 {
		t.Fatalf("página 2 esperada com 1 item: %+v", rPag2.M())
	}

	// Filtros de tipo, origem e busca
	rSaida := cA.do("GET", "/v1/movimentacoes-estoque?tipo=saida&origem=ajuste&q=Avaria", nil)
	expect(t, rSaida, 200)
	if tot := int(rSaida.M()["total"].(float64)); tot != 1 {
		t.Fatalf("filtro tipo=saida&origem=ajuste&q=Avaria: esperava 1, veio %d", tot)
	}

	// Isolamento multi-tenant: empresa B vê zero linhas
	rB := cB.do("GET", "/v1/movimentacoes-estoque", nil)
	expect(t, rB, 200)
	if tot := int(rB.M()["total"].(float64)); tot != 0 {
		t.Fatalf("isolamento falhou: empresa B viu %d movimentações", tot)
	}

	// Usuário restrito à loja principal sem permissão de custos: não vê custos e leva 403 na filial
	uSemCusto := usuarioComLojas(t, h, cA, "Estoquista", []string{"estoque.movimentacoes.ver"}, []string{bA.loja})
	rSem := uSemCusto.do("GET", "/v1/movimentacoes-estoque", nil)
	expect(t, rSem, 200)
	itSem := rSem.M()["items"].([]any)[0].(map[string]any)
	if _, tem := itSem["custo_unit"]; tem {
		t.Fatalf("usuário sem relatorios.custos.ver não deveria ver custo_unit: %+v", itSem)
	}
	expect(t, uSemCusto.do("GET", "/v1/movimentacoes-estoque?loja_id="+filialID, nil), 403)

	// Usuário sem estoque.movimentacoes.ver recebe 403
	uSemPerm := usuarioComLojas(t, h, cA, "SemMov", []string{"cadastros.clientes.ver"}, []string{bA.loja})
	expect(t, uSemPerm.do("GET", "/v1/movimentacoes-estoque", nil), 403)

	// MCP: mesma regra pelo mesmo service
	ctx := context.Background()
	s := h.sessaoMCP(t, cA, "mcp:read")
	res, err := s.CallTool(ctx, &mcp.CallToolParams{
		Name:      "listar_movimentacoes_estoque",
		Arguments: map[string]any{"busca": "Arroz", "tipo": "entrada"},
	})
	if err != nil || res.IsError {
		t.Fatalf("listar_movimentacoes_estoque: err=%v res=%s", err, textoMCP(res))
	}
	if !strings.Contains(textoMCP(res), "Arroz Integral 1kg") {
		t.Fatalf("MCP não trouxe o produto esperado: %s", textoMCP(res))
	}
}
