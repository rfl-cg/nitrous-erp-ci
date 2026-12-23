package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// ROB-144: «alterar» com o id zerado responde 404 e não cadastra nada (nos services, uuid.Nil é o pedido de um registro novo).
// Os corpos são válidos de propósito: sem a recusa, cada PUT criaria uma venda, um produto, uma compra ou um alternativo.
func TestVendasPutComIDZeradoNaoCadastra(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Id Zerado")
	x := montarVendas(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	zero := uuid.Nil.String()

	conta := func() (n [4]int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM pedidos), (SELECT count(*) FROM itens),
			(SELECT count(*) FROM compras), (SELECT count(*) FROM item_alternativos)`).Scan(&n[0], &n[1], &n[2], &n[3]); err != nil {
			t.Fatal(err)
		}
		return n
	}
	antes := conta()

	pedido := map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "custo_unit": "5"}}}
	for _, p := range []struct {
		rota  string
		corpo map[string]any
	}{
		{"/v1/vendas/" + zero, pedido},
		{"/v1/orcamentos/" + zero, pedido},
		{"/v1/produtos/" + zero, produto(x.b, "Fantasma", nil)},
		{"/v1/compras-produtos/" + zero, compra},
		{"/v1/produtos/" + x.arroz + "/alternativos/" + zero, map[string]any{"alternativo_id": x.copo}},
	} {
		r := c.do("PUT", p.rota, p.corpo)
		expect(t, r, 404)
		if d := r.M()["detail"]; d != "Registro não encontrado." {
			t.Errorf("PUT %s: detail = %v", p.rota, d)
		}
	}
	if depois := conta(); depois != antes {
		t.Fatalf("o id zerado gravou: pedidos, itens, compras, alternativos = %v, antes %v", depois, antes)
	}
}
