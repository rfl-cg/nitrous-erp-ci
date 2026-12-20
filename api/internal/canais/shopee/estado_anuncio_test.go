package shopee

import "testing"

// ROB-111: o mapa de estado de anúncio da Shopee não tinha teste. Valores do item_status da API de produtos da Shopee.
func TestEstadoAnuncioShopee(t *testing.T) {
	casos := []struct{ in, quer string }{
		{"NORMAL", "ativo"}, {"UNLIST", "pausado"}, {"REVIEWING", "em_revisao"}, {"BANNED", "inativo"},
		{"SELLER_DELETE", "encerrado"}, {"SHOPEE_DELETE", "encerrado"},
		{"normal", "ativo"}, {"  Unlist\t", "pausado"},
		{" NOVO_Estado ", "novo_estado"}, {"", ""}, {"  ", ""},
	}
	for _, c := range casos {
		if got := estadoAnuncio(c.in); got != c.quer {
			t.Fatalf("estadoAnuncio(%q) = %q, quero %q", c.in, got, c.quer)
		}
	}
}
