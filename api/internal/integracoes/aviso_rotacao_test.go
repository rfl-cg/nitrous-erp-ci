package integracoes

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

func chave32(t *testing.T) []byte {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func servicoComAnel(t *testing.T, atual byte, chaves map[byte][]byte, legado bool) *Service {
	t.Helper()
	anteriores := ""
	var cur []byte
	for id, k := range chaves {
		if id == atual {
			cur = k
			continue
		}
		if anteriores != "" {
			anteriores += ","
		}
		anteriores += strconv.Itoa(int(id)) + "=" + base64.StdEncoding.EncodeToString(k)
	}
	m, err := segredo.DaConfiguracaoAnel(segredo.Chaves{Atual: base64.StdEncoding.EncodeToString(cur), AtualID: int(atual), Anteriores: anteriores, AssinaturaLegada: legado}, true, "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := NovoCofre(m)
	if err != nil {
		t.Fatal(err)
	}
	return &Service{cofre: c}
}

// O endereço do aviso já registrado no provedor precisa continuar valendo: na janela de compatibilidade (assinatura antiga, HMAC
// direto da chave) e depois de uma rotação (assinatura da chave anterior).
func TestConferirAvisoAceitaAssinaturaAntigaEDaChaveAnterior(t *testing.T) {
	k1, k2 := chave32(t), chave32(t)
	tenant, conexao := uuid.New(), uuid.New()
	const prov = "mercadopago"

	// o que o código anterior ao SEG-16 emitia: HMAC da chave derivada, sem subchave de assinatura
	derivada, err := segredo.Subchave(k1, rotuloCofre)
	if err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, derivada)
	m.Write([]byte(textoAviso(prov, tenant.String(), conexao.String(), 3)))
	antigo := "3." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))

	semJanela := servicoComAnel(t, 1, map[byte][]byte{1: k1}, false)
	if _, ok := semJanela.ConferirAviso(prov, tenant, conexao, antigo); ok {
		t.Fatal("fora da janela, a assinatura antiga não vale")
	}
	comJanela := servicoComAnel(t, 1, map[byte][]byte{1: k1}, true)
	if rot, ok := comJanela.ConferirAviso(prov, tenant, conexao, antigo); !ok || rot != 3 {
		t.Fatalf("na janela, o endereço antigo vale: %d %v", rot, ok)
	}

	// emitido com a chave 1 (subchave), conferido depois de entrar a chave 2
	novo := comJanela.cofre.AssinarAviso(prov, tenant.String(), conexao.String(), 4)
	girou := servicoComAnel(t, 2, map[byte][]byte{1: k1, 2: k2}, false)
	if rot, ok := girou.ConferirAviso(prov, tenant, conexao, novo); !ok || rot != 4 {
		t.Fatalf("o endereço assinado com a chave anterior vale depois da rotação: %d %v", rot, ok)
	}
	// e o emitido agora (chave 2) vale; um de outra conexão, não
	atual := girou.cofre.AssinarAviso(prov, tenant.String(), conexao.String(), 4)
	if _, ok := girou.ConferirAviso(prov, tenant, conexao, atual); !ok {
		t.Fatal("o endereço novo vale")
	}
	if _, ok := girou.ConferirAviso(prov, tenant, uuid.New(), atual); ok {
		t.Fatal("outra conexão não confere")
	}
	// sem a chave 1 no ambiente, o endereço antigo deixa de valer
	semAnterior := servicoComAnel(t, 2, map[byte][]byte{2: k2}, false)
	if _, ok := semAnterior.ConferirAviso(prov, tenant, conexao, novo); ok {
		t.Fatal("sem a chave anterior, não confere")
	}
}
