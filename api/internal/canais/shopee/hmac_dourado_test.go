package shopee_test

import (
	"testing"

	"nitrous/api/internal/canais/shopee"
)

// DUP-257: as duas assinaturas da Shopee (push e chamada) não podem mudar com a troca pelo helper comum.
func TestAssinaturasShopeeDouradas(t *testing.T) {
	const chave = "chave-fixa-dourada"
	const push = "519007e0bd919b6bee7bc950e2a25b55b2d39f2f57fa6fa548ffa4135528bc65"
	if got := shopee.AssinaturaPush(chave, "https://x.test/push", []byte(`{"a":1}`)); got != push {
		t.Errorf("AssinaturaPush = %s, queria %s", got, push)
	}
	const chamada = "4d0a667bdbc4ee973cae61a6e3aa32ea0af93a5ac627aafb4bbf1406f6c9d3ef"
	if got := shopee.Assinar(chave, shopee.BasePublica(123, "/api/v2/shop/get", 1700000000)); got != chamada {
		t.Errorf("Assinar = %s, queria %s", got, chamada)
	}
}
