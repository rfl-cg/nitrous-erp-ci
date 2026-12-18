package app_test

import "testing"

// DUP-107: o token cortado (7 caracteres) é 422 em todo link público que usa httpapi.TokenLink, antes de procurar o documento.
func TestTokenLinkCortadoDa422NasRotasPublicas(t *testing.T) {
	h := setup(t)
	cortado := "abc1234"
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+cortado, nil), 422)
	expect(t, h.anon().do("GET", "/v1/publico/notas/"+cortado+"/danfe", nil), 422)
}
