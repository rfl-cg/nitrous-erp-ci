// Vetores da RFC 2268 (RC2), seção 5 (Test Vectors), na forma do teste do pacote
// golang.org/x/crypto/pkcs12/internal/rc2 (BSD, Copyright 2015 The Go Authors), que é a origem deste arquivo.
// Os casos de erro de New são nossos (TEST-23): chave vazia ou acima de 128 bytes e t1 fora de 1 a 1024.

package rc2

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestRFC2268Vetores(t *testing.T) {
	var tests = []struct {
		key    string
		plain  string
		cipher string
		t1     int
	}{
		{"0000000000000000", "0000000000000000", "ebb773f993278eff", 63},
		{"ffffffffffffffff", "ffffffffffffffff", "278b27e42e2f0d49", 64},
		{"3000000000000000", "1000000000000001", "30649edf9be7d2c2", 64},
		{"88", "0000000000000000", "61a8a244adacccf0", 64},
		{"88bca90e90875a", "0000000000000000", "6ccf4308974c267f", 64},
		{"88bca90e90875a7f0f79c384627bafb2", "0000000000000000", "1a807d272bbe5db1", 64},
		{"88bca90e90875a7f0f79c384627bafb2", "0000000000000000", "2269552ab0f85ca6", 128},
		{"88bca90e90875a7f0f79c384627bafb216f80a6f85920584c42fceb0be255daf1e", "0000000000000000", "5b78d3a43dfff1f1", 129},
	}
	for _, tt := range tests {
		k, _ := hex.DecodeString(tt.key)
		p, _ := hex.DecodeString(tt.plain)
		c, _ := hex.DecodeString(tt.cipher)

		b, err := New(k, tt.t1)
		if err != nil {
			t.Fatalf("New(%s, %d): %v", tt.key, tt.t1, err)
		}

		var dst [8]byte
		b.Encrypt(dst[:], p)
		if !bytes.Equal(dst[:], c) {
			t.Errorf("Encrypt(%s, %d): deu % 2x, quer % 2x", tt.key, tt.t1, dst, c)
		}

		b.Decrypt(dst[:], c)
		if !bytes.Equal(dst[:], p) {
			t.Errorf("Decrypt(%s, %d): deu % 2x, quer % 2x", tt.key, tt.t1, dst, p)
		}
	}
}

func TestNewRecusaChaveEParametroInvalidos(t *testing.T) {
	ok := make([]byte, 128)
	casos := []struct {
		nome string
		key  []byte
		t1   int
	}{
		{"chave vazia", nil, 64},
		{"chave de 129 bytes", make([]byte, 129), 64},
		{"t1 zero", []byte{1, 2, 3, 4, 5}, 0},
		{"t1 de 1025", []byte{1, 2, 3, 4, 5}, 1025},
		{"t1 negativo", []byte{1, 2, 3, 4, 5}, -8},
	}
	for _, c := range casos {
		b, err := New(c.key, c.t1)
		if err == nil || b != nil {
			t.Errorf("%s: New aceitou (erro %v)", c.nome, err)
		}
	}
	// os limites válidos continuam abrindo: 1 bit, 1024 bits e a chave de 128 bytes
	for _, c := range []struct {
		key []byte
		t1  int
	}{{[]byte{1}, 1}, {ok, 1024}, {[]byte{1, 2, 3, 4, 5}, 40}} {
		if _, err := New(c.key, c.t1); err != nil {
			t.Errorf("New(%d bytes, %d): %v", len(c.key), c.t1, err)
		}
	}
}
