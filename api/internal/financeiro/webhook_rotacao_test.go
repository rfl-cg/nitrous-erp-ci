package financeiro

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

// O endereço de webhook já registrado no banco continua valendo: assinatura antiga na janela e assinatura da chave anterior.
func TestTokenWebhookSobreviveARotacaoEAJanela(t *testing.T) {
	k1, k2 := make([]byte, 32), make([]byte, 32)
	_, _ = rand.Read(k1)
	_, _ = rand.Read(k2)
	e64 := base64.StdEncoding.EncodeToString
	derivar := func(cfg segredo.Chaves) *bancosAPI {
		m, err := segredo.DaConfiguracaoAnel(cfg, true, "")
		if err != nil {
			t.Fatal(err)
		}
		d, err := m.Derivar(rotuloCofreBancoAPI)
		if err != nil {
			t.Fatal(err)
		}
		return &bancosAPI{cofre: d}
	}
	tenant, conexao := uuid.New(), uuid.New()
	texto := fmt.Sprintf("webhook|%s|%s|%d", tenant, conexao, 2)

	sub, _ := segredo.Subchave(k1, rotuloCofreBancoAPI)
	mac := hmac.New(sha256.New, sub) // o que o código anterior emitia
	mac.Write([]byte(texto))
	antigo := "2." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	if _, ok := derivar(segredo.Chaves{Atual: e64(k1)}).tokenRotacao(tenant, conexao, antigo); ok {
		t.Fatal("fora da janela, a assinatura antiga não vale")
	}
	if rot, ok := derivar(segredo.Chaves{Atual: e64(k1), AssinaturaLegada: true}).tokenRotacao(tenant, conexao, antigo); !ok || rot != 2 {
		t.Fatalf("na janela vale: %d %v", rot, ok)
	}
	emitido := derivar(segredo.Chaves{Atual: e64(k1)}).tokenWebhook(tenant, conexao, 2)
	girou := derivar(segredo.Chaves{Atual: e64(k2), AtualID: 2, Anteriores: "1=" + e64(k1)})
	if rot, ok := girou.tokenRotacao(tenant, conexao, emitido); !ok || rot != 2 {
		t.Fatalf("depois da rotação o endereço emitido com a chave 1 vale: %d %v", rot, ok)
	}
	if _, ok := girou.tokenRotacao(tenant, uuid.New(), emitido); ok {
		t.Fatal("outra conexão não confere")
	}
}
