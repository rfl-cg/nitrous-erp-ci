package stone

import (
	"testing"

	"nitrous/api/internal/platform/texto"
)

// Cópia do laço que o CharsetReader da Stone usava antes do DUP-131 (gabarito: texto.DeLatin1(raw, false) tem de dar o mesmo).
func latin1Antigo(raw []byte) string {
	r := make([]rune, len(raw))
	for i, x := range raw {
		r[i] = rune(x)
	}
	return string(r)
}

func TestConversaoLatin1IgualAoCodigoAntigo(t *testing.T) {
	var casos [][]byte
	// Os 256 bytes isolados.
	for b := 0; b < 256; b++ {
		casos = append(casos, []byte{byte(b)})
	}
	casos = append(casos,
		[]byte("<Header>Ação, coração, Ônibus ç ã</Header>"),
		[]byte("\xe7\xe3\xff\x80\x9f"),
		[]byte("inválido \xff\xfe fim"),
		[]byte("\xf0\x9f\x98\x80"), // emoji em UTF-8, lido como quatro bytes Latin-1
		nil,
	)
	for _, raw := range casos {
		if g, w := texto.DeLatin1(raw, false), latin1Antigo(raw); g != w {
			t.Fatalf("conversão de %q = %q; antigo = %q", raw, g, w)
		}
	}
}

func TestConversaoLatin1LeAcentoDeLatin1(t *testing.T) {
	// ç = 0xE7 e ã = 0xE3 em Latin-1: «a\xe7\xe3o» tem de virar «ação».
	if g := texto.DeLatin1([]byte("a\xe7\xe3o"), false); g != "ação" {
		t.Fatalf("esperava «ação», veio %q", g)
	}
}
