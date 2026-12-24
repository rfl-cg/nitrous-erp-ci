package app_test

import "testing"

// PERM-16b: a reserva é sempre o que o pedido gravado passa dos limites do titular menos o que foi liberado sem crédito (achados da terceira
// revisão).

// Achado R1: outra pessoa diminui a venda e a reserva do vendedor fica com o que a venda ainda passa do limite dele.
func TestCreditoRodada3OutraPessoaDiminui(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Outro")
	x.ligar()
	expect(t, x.conceder(x.k.dono, "20", nil), 201)
	sit := x.situacaoEditavel()
	vc := x.vendedor
	venda := func(qtd int, extra map[string]any) map[string]any {
		return x.venda(sit, []linhaRevisao{{qtd, 12, 0}}, extra)
	}
	r := vc.do("POST", "/v1/vendas", venda(5, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	x.passo(x.k.dono.do("PUT", "/v1/vendas/"+id, venda(2, nil)), 200, id, 218, "o dono diminui")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(2, map[string]any{"observacoes": "só a observação"})), 200, id, 218, "o vendedor salva de novo")
}

// Achado R3: a liberação de uma linha não passa para a que entra no lugar, com o limite por item só ou também com o do pedido.
func TestCreditoRodada3TrocaDeLinha(t *testing.T) {
	for _, caso := range []struct {
		nome            string
		doPedido        bool
		desconto, usado int
	}{{"só por item", false, 12, 546}, {"com o limite do pedido", true, 15, 780}} {
		t.Run(caso.nome, func(t *testing.T) {
			h := setup(t)
			x := montarCredito(t, h, "Credito Linha")
			x.ligar()
			if caso.doPedido {
				grupo := ""
				if err := h.db.Sys.QueryRow(t.Context(), `SELECT grupo_id::text FROM users WHERE id = $1`, x.vendedorID).Scan(&grupo); err != nil {
					t.Fatal(err)
				}
				expect(t, limites8(x.k.dono, "grupo", grupo, linha8("vendas.desconto_pedido_pct", "valor", "5", "30")), 200)
			}
			sit := x.situacaoEditavel()
			vc := x.vendedor
			r := vc.do("POST", "/v1/vendas", x.venda(sit, []linhaRevisao{{5, 12, 0}}, map[string]any{"codigo_gerente": "7070"}))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			expect(t, x.conceder(x.k.dono, "20", nil), 201)
			troca := x.venda(sit, []linhaRevisao{{5, caso.desconto, 0}}, nil)
			troca["itens"].([]map[string]any)[0]["item_id"] = x.k.x.copo
			x.passo(vc.do("PUT", "/v1/vendas/"+id, troca), 200, id, caso.usado, "troca de linha")
		})
	}
}
