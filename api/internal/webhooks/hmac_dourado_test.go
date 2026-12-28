package webhooks

import "testing"

// DUP-257: o «v1» do Nitrous-Signature não pode mudar um byte com a troca do HMAC à mão pelo helper comum (valor calculado fora do Go).
func TestAssinaturaHexDourada(t *testing.T) {
	const quer = "7d53b0b44d7fcebc72369269ee2b3a6c9ac8b9b3d84b71f251ce5a6117965da3"
	if got := assinaturaHex("1700000000", []byte(`{"a":1}`), "chave-fixa-dourada"); got != quer {
		t.Fatalf("assinaturaHex = %s, queria %s", got, quer)
	}
}
