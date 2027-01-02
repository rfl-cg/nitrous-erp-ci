package app_test

import (
	"fmt"
	"testing"
)

// gestaoclick-63: a conta de canal sem tabela escolhida publica pelo preço da loja dela (e, sem preço lá, pelo padrão); o pedido
// entra pelo preço que o canal recebeu. Empresa de uma tabela só não muda. Dados inventados.
func TestPrecoNaLojaCanalSemTabela(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Preço Loja", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	pub := &cenarioPub{cenarioML: x.cenarioML, conta: conta, b: x.b}
	fiscal := map[string]any{"ncm": "10063021", "origem": 0}
	item := pub.produto(t, "Tênis da Loja", "LOJA-1", "10", "50", "150", 1, fiscal)
	soPadrao := pub.produto(t, "Tênis sem Preço na Loja", "LOJA-2", "10", "50", "150", 1, fiscal)
	sugerido := func(item string) any {
		t.Helper()
		r := x.c.do("GET", "/v1/canais/publicacao/opcoes?conta_id="+conta.String()+"&item_id="+item+"&categoria_id=MLB23332", nil)
		expect(t, r, 200)
		return r.M()["preco_sugerido"]
	}
	igualPreco(t, "sem tabela própria", sugerido(item), "150.00")

	tabelaPropriaNoBanco(t, x.h, x.tenant.String(), x.b.loja, item, "170.00")
	igualPreco(t, "preço sugerido na loja", sugerido(item), "170.00")
	igualPreco(t, "item sem preço na loja", sugerido(soPadrao), "150.00")

	r := x.c.do("POST", "/v1/canais/anuncios/publicar", pub.pedido(item, nil))
	expect(t, r, 202)
	id := r.M()["id"].(string)
	rodadasCanais(t, x.h, 3)
	got := pub.publicacao(t, id)
	posts := x.mundo.Publicados()
	if got["estado"] != "publicada" || len(posts) != 1 {
		t.Fatalf("publicação: %v %d", got, len(posts))
	}
	publicado := fmt.Sprint(posts[0]["price"])
	igualPreco(t, "preço enviado ao canal", publicado, "170.00")

	x.mundo.AdicionarPedido(pedidoML("3000001", "pago", got["ext_id"].(string), "LOJA-1", 1, publicado, "0", cpfComprador))
	x.importarPedidos(t, conta)
	venda := x.c.do("GET", "/v1/vendas/"+x.pedido(t, "3000001")["pedido_id"].(string), nil)
	expect(t, venda, 200)
	igualPreco(t, "linha do pedido que entrou", venda.M()["itens"].([]any)[0].(map[string]any)["valor_unit"], "170.00")
}
