package app_test

import (
	"context"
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
