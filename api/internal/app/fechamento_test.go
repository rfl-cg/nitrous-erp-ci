package app_test

import (
	"context"
	"strings"
	"testing"
)

func fecharArea(t *testing.T, c *client, area, ate string) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/config/fechamento", map[string]any{"area": area, "bloqueado_ate": ate}), 200)
}

// OE-01: sem data nada muda; com data, vendas, compras, financeiro e estoque recusam; a exceção libera e fica na auditoria.
func TestFechamentoDePeriodo(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Fechamento Periodo")
	x := montarVendas(t, c)
	b := x.b
	fin := montarFin(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")

	// documentos antigos, criados com tudo aberto
	venda := vendaArroz(t, c, x, "1", map[string]any{})
	vid := venda["id"].(string)
	r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "custo_unit": "5,00"}}})
	expect(t, r, 201)
	cid := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(nil))
	expect(t, r, 201)
	lid := r.M()["id"].(string)

	var est struct {
		Bloqueios []map[string]any
		Hoje      string
	}
	r = c.do("GET", "/v1/config/fechamento", nil)
	expect(t, r, 200)
	r.JSON(&est)
	if len(est.Bloqueios) != 4 || est.Bloqueios[0]["bloqueado_ate"] != nil {
		t.Fatalf("padrão sem bloqueio: %s", r.Body)
	}
	// data no futuro e área inválida
	expect(t, c.do("PUT", "/v1/config/fechamento", map[string]any{"area": "vendas", "bloqueado_ate": "2999-01-01"}), 422)
	expect(t, c.do("PUT", "/v1/config/fechamento", map[string]any{"area": "outra", "bloqueado_ate": "2026-11-01"}), 422)

	// ---- vendas ----
	fecharArea(t, c, "vendas", "2026-11-10")
	novaVenda := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	r = c.do("POST", "/v1/vendas", novaVenda)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	novaVenda["data"] = "2026-11-12"
	expect(t, c.do("POST", "/v1/vendas", novaVenda), 201)
	edit := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "observacoes": "mudou", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	expect(t, c.do("PUT", "/v1/vendas/"+vid, edit), 409)
	expect(t, c.do("PUT", "/v1/vendas/"+vid+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 409)
	expect(t, c.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{vid}}), 409)
	// as outras áreas seguem abertas: compra antiga ainda edita
	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "custo_unit": "5,00"}}}), 201)

	// ---- exceção ----
	expect(t, c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "vendas", "minutos": 60, "motivo": ""}), 422)
	r = c.do("POST", "/v1/config/fechamento/excecoes", map[string]any{"area": "vendas", "minutos": 30, "motivo": "Correção pedida pelo contador"})
	expect(t, r, 201)
	exc := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/vendas/"+vid, edit), 200)
	var usos int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade = 'fechamento' AND acao = 'excecao_usada'`).Scan(&usos); err != nil || usos == 0 {
		t.Fatalf("o uso da exceção deveria estar na auditoria (%d, %v)", usos, err)
	}
	expect(t, c.do("DELETE", "/v1/config/fechamento/excecoes/"+exc, nil), 204)
	expect(t, c.do("PUT", "/v1/vendas/"+vid, edit), 409)

	// ---- compras ----
	fecharArea(t, c, "compras", "2026-11-10")
	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "custo_unit": "5,00"}}}
	expect(t, c.do("POST", "/v1/compras-produtos", compra), 409)
	expect(t, c.do("PUT", "/v1/compras-produtos/"+cid, compra), 409)
	expect(t, c.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{cid}}), 409)
	compra["data_emissao"] = "2026-11-12"
	expect(t, c.do("POST", "/v1/compras-produtos", compra), 201)

	// ---- financeiro ----
	fecharArea(t, c, "financeiro", "2026-11-10")
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(nil)), 409) // competência 2026-11-01
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"competencia": "2026-11-12"})), 201)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-pagar/"+lid, fin.pagar(map[string]any{"descricao": "Outro"})), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{"data": "2026-11-09"}), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{"data": "2026-11-12"}), 200)
	// estornar baixa dentro do período já fechado, depois de fechar até a data da baixa
	fecharArea(t, c, "financeiro", "2026-11-13")
	r = c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/cancelar-confirmacao", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("estorno: %s", r.Body)
	}
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"competencia": "2026-11-13"}))
	expect(t, r, 409)

	// ---- estoque: fechar até hoje bloqueia ajuste e zerar ----
	ajuste := map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	expect(t, c.do("POST", "/v1/ajustes-estoque", ajuste), 201)
	fecharArea(t, c, "estoque", est.Hoje)
	expect(t, c.do("POST", "/v1/ajustes-estoque", ajuste), 409)
	expect(t, c.do("POST", "/v1/ajustes-estoque/zerar", map[string]any{}), 409)
	fecharArea(t, c, "estoque", "")
	expect(t, c.do("POST", "/v1/ajustes-estoque", ajuste), 201)
	_ = b

}

func TestIsolamentoFechamento(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Fechamento Isolamento A")
	bc, _ := h.empresa("Fechamento Isolamento B")
	fecharArea(t, a, "vendas", "2026-11-10")
	var est struct{ Bloqueios []map[string]any }
	bc.do("GET", "/v1/config/fechamento", nil).JSON(&est)
	for _, b := range est.Bloqueios {
		if b["bloqueado_ate"] != nil {
			t.Fatalf("B viu o fechamento da A: %v", b)
		}
	}
	// B é livre para vender em data que a A tem fechada
	x := montarVendas(t, bc)
	expect(t, bc.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 201)
	// RLS e FK composta
	var tenantB, userA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Fechamento Isolamento B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT u.id::text FROM users u JOIN tenants t ON t.id = u.tenant_id WHERE t.nome = 'Fechamento Isolamento A'`).Scan(&userA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO periodo_excecoes (id, tenant_id, area, usuario_id, ate, motivo) VALUES (gen_random_uuid(), $1, 'vendas', $2, now() + interval '1 hour', 'x')`, tenantB, userA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar usuário de outra empresa: %v", err)
	}
}
