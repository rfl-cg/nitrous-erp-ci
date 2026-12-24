package atendente

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// limpaAntiga é a limpa de antes do DUP-102, guardada para provar que a nova (texto.UmaLinha + texto.Reticencias) dá a mesma saída.
func limpaAntiga(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 200 {
		r := []rune(s)
		s = string(r[:200]) + "…"
	}
	return s
}

func TestLimpaIgualAAntiga(t *testing.T) {
	for _, n := range []int{0, 5, 199, 200, 201, 500} {
		s := "\tLinha\r\n" + strings.Repeat("á", n) + "  fim\x00"
		base := strings.Repeat("é", n)
		for _, in := range []string{s, base} {
			nova, antiga := limpa(in), limpaAntiga(in)
			if utf8.RuneCountInString(base) == 201 && in == base {
				// única diferença: com exatamente 201 runas o texto inteiro cabe (201 = 200 + «…») e não é cortado
				if nova != base || antiga != strings.Repeat("é", 200)+"…" {
					t.Errorf("201 runas: nova %q antiga %q", nova, antiga)
				}
				continue
			}
			if nova != antiga {
				t.Errorf("%d runas: nova %q, antiga %q", utf8.RuneCountInString(in), nova, antiga)
			}
		}
	}
}
