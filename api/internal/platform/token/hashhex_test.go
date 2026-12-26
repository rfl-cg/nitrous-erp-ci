package token

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// As formas antigas, copiadas como estavam nos 26 pontos trocados (DUP-117), para provar que o resumo guardado no banco
// (idempotência, remessa, retorno, cartões, migração, cache) continua byte a byte o mesmo.
func hexDeBytesAntigo(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func hexDeTextoAntigo(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
func hexCortadoAntigo(b []byte, n int) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:n])
}

func TestHashHexDe(t *testing.T) {
	const abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := HashHexDe([]byte("abc")); got != abc {
		t.Fatalf("HashHexDe(abc) = %s", got)
	}
	if got := HashHexDe(nil); got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("HashHexDe(nil) = %s", got)
	}
	entradas := [][]byte{
		nil, {}, []byte("abc"), []byte("banco-api|123|10.00"), []byte("ação|ç|€"),
		{0, 1, 2, 0xff, 0xfe, 0}, bytes.Repeat([]byte{0x80}, 1000), []byte("a\x00b\x00c"),
	}
	for _, b := range entradas {
		inteiro := HashHexDe(b)
		if len(inteiro) != 64 || inteiro != hexDeBytesAntigo(b) {
			t.Errorf("HashHexDe(%q) = %s, antigo %s", b, inteiro, hexDeBytesAntigo(b))
		}
		// texto e bytes dão o mesmo resumo: os pontos com string usam HashHex, os com []byte usam HashHexDe
		if s := string(b); HashHex(s) != inteiro || hexDeTextoAntigo(s) != inteiro {
			t.Errorf("HashHex(%q) difere de HashHexDe", s)
		}
		// os cortes em uso: h[:8] (conector), h[:12] (publicar), h[:16] (shopify, iaresumo, migracao)
		for _, n := range []int{8, 12, 16} {
			if got := inteiro[:2*n]; got != hexCortadoAntigo(b, n) {
				t.Errorf("corte de %d bytes de %q: %s, antigo %s", n, b, got, hexCortadoAntigo(b, n))
			}
		}
	}
	if HashHexDe([]byte("abc"))[:16] != "ba7816bf8f01cfea" {
		t.Error("corte de 8 bytes de abc")
	}
}
