package app_test

import (
	"context"
	"strings"
	"testing"
)

func TestAcessoPERM10Credito(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Credito Dez")
	sit := x.k.dono.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Com financeiro", "cor": "verde", "lanca_financeiro": true})
	expect(t, sit, 201)
	x.limites(linha8("credito.venda_prazo_sem_limite", "valor", "0", "0"), linha8("credito.exceder_limite_valor", "valor", "15.60", "20"))
	venda := x.pedido("1", "", map[string]any{"situacao_id": sit.M()["id"], "parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": "15.60", "forma_id": x.k.x.formaDinheiro}}})
	x.modo(`{"vendas":"ativo"}`)
	vender := func() resp { return x.vendedor.do("POST", "/v1/vendas", venda) }
	expect(t, vender(), 409)
	if _, err := h.db.Sys.Exec(context.Background(), "UPDATE pessoas SET limite_credito=0 WHERE id=$1", x.k.x.cliente); err != nil {
		t.Fatal(err)
	}
	expect(t, vender(), 201)
	venda["codigo_gerente"] = "7070"
	expect(t, vender(), 409)
}

func TestAcessoPERM10AtrasoEBloqueio(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Credito Atraso")
	c := x.k.dono
	sit := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Cobrança a prazo", "cor": "verde", "lanca_financeiro": true})
	expect(t, sit, 201)
	venda := x.pedido("1", "", map[string]any{"situacao_id": sit.M()["id"], "parcelas": []map[string]any{{"vencimento": "2099-01-01", "valor": "15.60", "forma_id": x.k.x.formaDinheiro}}})
	x.limites(linha8("credito.dias_atraso_max", "valor", "0", "0"), linha8("credito.vender_cliente_bloqueado", "valor", "0", "0"))
	expect(t, x.vendedor.do("POST", "/v1/vendas", venda), 201)
	x.modo(`{"vendas":"ativo"}`)
	ag := h.sessaoMCP(t, x.vendedor, "mcp:read", "mcp:write")
	vencer := func(dias int) {
		tag, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET vencimento=(now() AT TIME ZONE 'America/Sao_Paulo')::date-$2::int WHERE pessoa_id=$1`, x.k.x.cliente, dias)
		if err != nil || tag.RowsAffected() == 0 {
			t.Fatalf("vencimento: %v %v", tag, err)
		}
	}
	vencer(0)
	if _, err := chamarMCP(ag, "criar_venda", venda); err != nil {
		t.Fatal(err)
	}
	vencer(1)
	if _, err := chamarMCP(ag, "criar_venda", venda); err == nil || !strings.Contains(err.Error(), "a prazo") {
		t.Fatalf("atraso: %v", err)
	}
	expect(t, c.do("PUT", "/v1/clientes/"+x.k.x.cliente+"/situacao-venda", map[string]any{"situacao": "bloqueado", "motivo": "Revisão cadastral"}), 200)
	expect(t, x.vendedor.do("POST", "/v1/vendas", x.pedido("1", "", map[string]any{"codigo_gerente": "7070"})), 409)
}
