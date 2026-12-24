package app_test

import "testing"

// SONDA da revisão: linhas de um número SEM cadastro (sem cliente_id) com um pedido vivo de outro cliente aberto.
func TestSondaRevisaoMisturaDeCliente(t *testing.T) {
	h := setup(t)
	novoAppLerPedido(t, h, &llmFalso{roteiro: func(int, map[string]any) string { return respTexto("{}") }})
	c, _ := h.empresa("Loja Sonda Mistura")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{"cliente_id": x.cliente, "linhas": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 200)
	pid, _ := pedidoVivoDe(r.M())["pedido_id"].(string)
	r = c.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{"linhas": []map[string]any{{"item_id": x.limao, "quantidade": "7"}}})
	var orc map[string]any
	c.do("GET", "/v1/orcamentos/"+pid, nil).JSON(&orc)
	t.Logf("SONDA status=%d itens no orcamento do cliente A=%d cliente=%v", r.Status, len(orc["itens"].([]any)), orc["cliente_nome"])
}
