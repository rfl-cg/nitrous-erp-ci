package pacote

import "testing"

// DUP-257: o MAC do link de download não pode mudar com a troca pelo helper comum.
func TestMacDourado(t *testing.T) {
	const quer = "af9919e2aa10478b77dc344149d79cfab48d1faf0a89327ce5096966119ddce8"
	if got := macCom([]byte("chave-fixa-dourada"), "t.i.1700000000.1"); got != quer {
		t.Fatalf("macCom = %s, queria %s", got, quer)
	}
}
