package texto

import "testing"

func TestEspacosEUmaLinha(t *testing.T) {
	casos := []struct{ nome, in, espacos, umaLinha string }{
		{"vazio", "", "", ""},
		{"só espaços", " \t\r\n ", "", ""},
		{"espaços duplos", "  a  b   c  ", "a b c", "a b c"},
		{"tabulação", "a\tb", "a b", "a b"},
		{"CR/LF", "Olá\r\nBcc: x@y.z\n  fim", "Olá Bcc: x@y.z fim", "Olá Bcc: x@y.z fim"},
		{"U+2028 e U+2029", "a b c", "a b c", "a b c"},
		// U+202E (inversão de direção, Cf) não é espaço: Espacos mantém, UmaLinha troca por espaço
		{"U+202E", "a\u202eb", "a\u202eb", "a b"},
		// C1 (U+0085 é espaço para strings.Fields; U+0090 não)
		{"C1", "a\u0090b\u0085c", "a\u0090b c", "a b c"},
		{"DEL e C0", "a\x7fb\x00c", "a\x7fb\x00c", "a b c"},
		// ZWJ fica (emoji composto)
		{"ZWJ", "👨‍👩", "👨‍👩", "👨‍👩"},
	}
	for _, c := range casos {
		if got := Espacos(c.in); got != c.espacos {
			t.Errorf("%s: Espacos(%q) = %q, quer %q", c.nome, c.in, got, c.espacos)
		}
		if got := UmaLinha(c.in); got != c.umaLinha {
			t.Errorf("%s: UmaLinha(%q) = %q, quer %q", c.nome, c.in, got, c.umaLinha)
		}
	}
}
