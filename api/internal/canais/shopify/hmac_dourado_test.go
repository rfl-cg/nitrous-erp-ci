package shopify

import "testing"

// DUP-257: o retorno da instalação (hexadecimal) e o aviso (base64, que fica fora do helper hexadecimal) não podem mudar um byte.
func TestAssinaturasShopifyDouradas(t *testing.T) {
	const chave = "chave-fixa-dourada"
	const retorno = "4813378f4e4d69b8a2c7804a441993c0ad079703f50aa21e7757c148f79eac1c"
	if got := AssinaturaRetorno(chave, "code=abc&shop=loja.myshopify.com&timestamp=1700000000"); got != retorno {
		t.Errorf("AssinaturaRetorno = %s, queria %s", got, retorno)
	}
	const aviso = "umjfJwAkS46xfn11SV1ADBnlRRyh52roDk/p5VQPZAE="
	if got := AssinaturaAviso(chave, []byte(`{"a":1}`)); got != aviso {
		t.Errorf("AssinaturaAviso = %s, queria %s", got, aviso)
	}
}
