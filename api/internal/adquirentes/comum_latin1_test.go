package adquirentes

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Cópia do ParaLatin1 que existia aqui antes do DUP-131 (gabarito: a saída tem de continuar byte a byte igual). Só as letras fora do
// Latin-1 que têm base ASCII («ś», «ő», «ğ»…) mudam, de «?» para a letra sem acento, porque o texto.Latin1 é o do DUP-110; elas
// têm o próprio caso abaixo.
func paraLatin1Antigo(s string) string {
	if !utf8.ValidString(s) {
		return s
	}
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if r < 256 {
			b.WriteByte(byte(r))
		} else {
			b.WriteByte('?')
		}
	}
	return b.String()
}

func TestParaLatin1IgualAoCodigoAntigo(t *testing.T) {
	var casos []string
	// Os 256 bytes isolados: 0x00–0x7F são ASCII, 0x80–0xFF são UTF-8 inválido quando sozinhos.
	for b := 0; b < 256; b++ {
		casos = append(casos, string([]byte{byte(b)}))
	}
	// Os 256 pontos de código como texto válido (acentos do Latin-1 e a faixa acima).
	for r := rune(0); r < 256; r++ {
		casos = append(casos, string(r))
	}
	casos = append(casos,
		"", "ASCII simples 123 |;,", "Ação, coração, pão, Ônibus, ÀÉÍÓÚ àéíóú ãõ ñ ü Ç ç º ª",
		"preço: €10", "ł Ł œ Œ ı", "\U0001F600 emoji \U0001F4B8", "日本語",
		"inválido \xff\xfe fim", "\xc3", "\xe2\x82", "\xf0\x9f\x98", "ação\xff",
	)
	for _, s := range casos {
		if g, w := ParaLatin1(s), paraLatin1Antigo(s); g != w {
			t.Fatalf("ParaLatin1(%q) = %q; antigo = %q", s, g, w)
		}
	}
}

func TestParaLatin1Casos(t *testing.T) {
	cases := []struct{ em, want string }{
		{"Ação", "A\xe7\xe3o"}, // Latin-1: ç = 0xE7, ã = 0xE3
		{"€", "?"},
		{"ś ő ğ", "s o g"}, // DUP-110: a letra fora do Latin-1 com base ASCII perde só o acento (antes virava «?»)
		{"\U0001F600", "?"},
		{"ok\xff", "ok\xff"}, // UTF-8 inválido passa sem mudar
	}
	for _, c := range cases {
		if g := ParaLatin1(c.em); g != c.want {
			t.Errorf("ParaLatin1(%q) = %q; quer %q", c.em, g, c.want)
		}
	}
}
