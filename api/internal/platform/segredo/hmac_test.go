package segredo

import (
	"encoding/hex"
	"strings"
	"testing"
)

// Os valores esperados foram calculados fora do Go (python hmac/hashlib), para o código e o teste não errarem juntos.
func TestHMACHexDourado(t *testing.T) {
	chave := []byte("chave-fixa-dourada")
	const corpo = "ba68df2700244b8eb17e7d75495d400c19e5451ca1e76ae80e4fe9e5540f6401" // HMAC({"a":1})
	if got := HMACHex(chave, []byte(`{"a":1}`)); got != corpo {
		t.Errorf("uma parte: %s", got)
	}
	// Várias partes valem como uma só, concatenada.
	const ts = "7d53b0b44d7fcebc72369269ee2b3a6c9ac8b9b3d84b71f251ce5a6117965da3" // HMAC("1700000000." + {"a":1})
	if got := HMACHex(chave, []byte("1700000000"), []byte("."), []byte(`{"a":1}`)); got != ts {
		t.Errorf("três partes: %s", got)
	}
	if got := HMACHex(chave, []byte("1700000000."), []byte(`{"a":1}`)); got != ts {
		t.Errorf("duas partes: %s", got)
	}
	if got := HMACHex(chave); len(got) != 64 {
		t.Errorf("sem partes: %q", got)
	}
}

// DUP-259: HMAC devolve os bytes crus da mesma conta; várias partes valem como uma só.
func TestHMACDourado(t *testing.T) {
	chave := []byte("chave-fixa-dourada")
	const quer = "7d53b0b44d7fcebc72369269ee2b3a6c9ac8b9b3d84b71f251ce5a6117965da3" // HMAC("1700000000." + {"a":1})
	if got := hex.EncodeToString(HMAC(chave, []byte("1700000000"), []byte("."), []byte(`{"a":1}`))); got != quer {
		t.Errorf("três partes: %s", got)
	}
	if got := HMAC(chave); len(got) != 32 {
		t.Errorf("sem partes: %x", got)
	}
}

func TestHMACHexIgual(t *testing.T) {
	chave := []byte("chave-fixa-dourada")
	corpo := []byte(`{"a":1}`)
	bom := HMACHex(chave, corpo)
	if !HMACHexIgual(chave, bom, corpo) {
		t.Error("assinatura certa recusada")
	}
	if !HMACHexIgual(chave, strings.ToUpper(bom), corpo) {
		t.Error("hexadecimal em maiúsculas deve conferir (como a conferência de cada serviço antes)")
	}
	recusados := map[string]string{
		"vazio":          "",
		"não hex":        strings.Repeat("zz", 32),
		"curto":          bom[:62],
		"ímpar":          bom[:63],
		"longo":          bom + "00",
		"com espaço":     " " + bom,
		"outro conteúdo": HMACHex(chave, []byte("outro")),
	}
	for nome, r := range recusados {
		if HMACHexIgual(chave, r, corpo) {
			t.Errorf("%s: aceito", nome)
		}
	}
	if HMACHexIgual([]byte("outra-chave"), bom, corpo) {
		t.Error("chave errada aceita")
	}
}

// DUP-259: hmacDe é o que assina o endereço que o banco chama (já cadastrado lá fora): os bytes não mudam.
// Valor calculado fora do Go (python hmac e openssl).
func TestHMACDeDourado(t *testing.T) {
	const quer = "a49e8311da4cd89c8aacc5c2a83c66ac4c8c3cb153a0dceba97780ee87201921"
	if got := hex.EncodeToString(hmacDe([]byte("chave-fixa-dourada"), "texto fixo ção")); got != quer {
		t.Errorf("hmacDe = %s, queria %s", got, quer)
	}
}
