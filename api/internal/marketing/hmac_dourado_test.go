package marketing

import (
	"encoding/hex"
	"testing"

	"github.com/google/uuid"
)

// DUP-259: a assinatura do link e o hash do e-mail que vai nele não podem mudar um byte (há link já enviado por e-mail).
// Valores calculados fora do Go (python hmac e openssl).
func TestAssinaturasDeLinkDouradas(t *testing.T) {
	chave := []byte("chave-fixa-dourada")
	const link = "a6802dbea7d7671d61bfb907e50c62a5aaea55465e2a6a180997c680a0c6d917"
	if got := hex.EncodeToString(assinaturaCom(chave, []byte(`{"a":1}`))); got != link {
		t.Errorf("assinaturaCom = %s, queria %s", got, link)
	}
	empresa := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	const email = "1e2f5997c568fd9daedd20da564ab5f984a85aaab98e4f28323eacf82f6548f4"
	h := hashEmailCom(chave, empresa, "  Cliente@Nitrous.Test ")
	if got := hex.EncodeToString(h[:]); got != email {
		t.Errorf("hashEmailCom = %s, queria %s", got, email)
	}
}
