package fake

import "testing"

// DUP-257: a assinatura do servidor falso não pode mudar com a troca pelo helper comum.
func TestAssinarDourado(t *testing.T) {
	const quer = "0fb48d5dafef56da4b3db29ca0b3c83833d164340b2c8ee758f8b83b8ea9bb5d"
	if got := Assinar([]byte(`{"a":1}`)); got != quer {
		t.Fatalf("Assinar = %s, queria %s", got, quer)
	}
}
