package iaresumo

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// limpaAntiga é a limpa de antes do DUP-102, guardada para provar que a nova (texto.UmaLinha + texto.Reticencias) dá a mesma saída.
func limpaAntiga(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

func TestLimpaIgualAAntiga(t *testing.T) {
	for _, max := range []int{60, 100, 200} {
		for _, n := range []int{0, 5, 59, 60, 61, 99, 100, 101, 199, 200, 201, 500} {
			for _, in := range []string{strings.Repeat("é", n), "\tLinha\r\n" + strings.Repeat("á", n) + "  fim\x00"} {
				if nova, antiga := limpa(in, max), limpaAntiga(in, max); nova != antiga {
					t.Errorf("max %d, %d runas: nova %q, antiga %q", max, utf8.RuneCountInString(in), nova, antiga)
				}
			}
		}
	}
}
