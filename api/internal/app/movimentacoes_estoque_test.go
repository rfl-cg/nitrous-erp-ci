package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestListarMovimentacoesEstoque(t *testing.T) {
	h := setup(t)
	cA, _ := h.empresa("mov-a@nitrous.test")
	bA := carregarBase(t, cA)
	cB, _ := h.empresa("mov-b@nitrous.test")

	p := cA.do("POST", "/v1/produtos", produto(bA, "Arroz Integral 1kg", map[string]any{
		"codigo": "ARR-01", "valor_custo": "10.00", "valor_venda": "18.00", "estoque_inicial": "5",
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

	// HTTP: todas, entradas, saídas, ajustes e busca
	r := cA.do("GET", "/v1/movimentacoes-estoque?loja_id="+bA.loja, nil)
	expect(t, r, 200)
	if tot := int(r.M()["total"].(float64)); tot < 3 {
		t.Fatalf("esperava ao menos 3 movimentações, veio %d", tot)
	}
	itens := r.M()["items"].([]any)
	primeiro := itens[0].(map[string]any)
	if primeiro["tipo"] != "saida" || primeiro["quantidade"] != "2" || primeiro["saldo_apos"] != "13" {
		t.Fatalf("ordem mais recente primeiro incorreta: %+v", primeiro)
	}
	if primeiro["custo_unit"] == nil || primeiro["custo_total"] == nil {
		t.Fatalf("admin deveria ver custo_unit e custo_total: %+v", primeiro)
	}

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

	// Usuário sem permissão de ver custos não recebe custo_unit nem custo_total
	uSemCusto := usuarioComLojas(t, h, cA, "Estoquista", []string{"estoque.movimentacoes.ver"}, []string{bA.loja})
	rSem := uSemCusto.do("GET", "/v1/movimentacoes-estoque", nil)
	expect(t, rSem, 200)
	itSem := rSem.M()["items"].([]any)[0].(map[string]any)
	if _, tem := itSem["custo_unit"]; tem {
		t.Fatalf("usuário sem relatorios.custos.ver não deveria ver custo_unit: %+v", itSem)
	}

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
