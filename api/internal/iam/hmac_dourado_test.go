package iam

import (
	"encoding/hex"
	"testing"

	"github.com/google/uuid"
)

// DUP-257: o hash do código, o do destino e a impressão da senha não podem mudar com a troca pelo helper comum.
func TestHashesHexDourados(t *testing.T) {
	chave := []byte("chave-fixa-dourada")
	id := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	uid := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	if got, quer := hashCodigoCom(chave, id, uid, "login", "123456"), "082ff68906771d04d85fff5c30c29723cd11605a95f26b428dcd85a84539048d"; got != quer {
		t.Errorf("hashCodigoCom = %s, queria %s", got, quer)
	}
	if got, quer := hashNumeroCom(chave, "+5511999990000"), "74da6695a83130b82983fd5cb46d87205213b7bd3c2fd8fd97d5df11f248add4"; got != quer {
		t.Errorf("hashNumeroCom = %s, queria %s", got, quer)
	}
	if got, quer := impressaoSenha(chave, "hash-da-senha"), "56c6927849635e7b"; got != quer {
		t.Errorf("impressaoSenha = %s, queria %s", got, quer)
	}
}

// DUP-259: a assinatura em bytes crus do código e do cancelamento de e-mail (vai dentro do token enviado) não muda.
// Valor calculado fora do Go (python hmac e openssl).
func TestAssinaturaEmailDourada(t *testing.T) {
	const quer = "0ca2b551b5186ddce8b7c92094f159548325b74fe2f9e1d3ca4c60427f3473ae"
	got := hex.EncodeToString(assinarEmailCom([]byte("chave-fixa-dourada"), "codigo-email", "11111111-2222-3333-4444-555555555555:123456"))
	if got != quer {
		t.Errorf("assinarEmailCom = %s, queria %s", got, quer)
	}
}
