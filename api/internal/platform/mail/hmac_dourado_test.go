package mail

import (
	"encoding/hex"
	"testing"
)

// DUP-259: a assinatura do token de descadastro não pode mudar um byte (o link já foi enviado por e-mail).
// Valor calculado fora do Go (python hmac e openssl).
func TestAssinaturaDescadastroDourada(t *testing.T) {
	hash := make([]byte, 32)
	for i := range hash {
		hash[i] = byte(i)
	}
	const quer = "a25b3a150e0fe886bf02d37b1dc45ebafa27f5773e9b86e3c8c3aa2207c91fc9"
	if got := hex.EncodeToString(assinarDescadastro([]byte("chave-fixa-dourada"), hash)); got != quer {
		t.Errorf("assinarDescadastro = %s, queria %s", got, quer)
	}
}
