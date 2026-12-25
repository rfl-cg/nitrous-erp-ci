package conversa

import (
	"strings"
	"testing"
	"unicode"
)

// normalizarAntigo é a versão de antes do DUP-23 (tabela de acentos na mão). Fica só como prova de que a troca por
// br.SemAcento não mudou nenhuma letra que ela tratava.
func normalizarAntigo(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'á', 'à', 'â', 'ã', 'ä':
			r = 'a'
		case 'é', 'è', 'ê', 'ë':
			r = 'e'
		case 'í', 'ì', 'î', 'ï':
			r = 'i'
		case 'ó', 'ò', 'ô', 'õ', 'ö':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü':
			r = 'u'
		case 'ç':
			r = 'c'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '%' || r == '/' || r == ',' || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	runas := []rune(b.String())
	for i, r := range runas {
		if r == ',' || r == '.' {
			if !(i > 0 && i+1 < len(runas) && unicode.IsDigit(runas[i-1]) && unicode.IsDigit(runas[i+1])) {
				runas[i] = ' '
			}
		}
	}
	return strings.Join(strings.Fields(string(runas)), " ")
}

func TestNormalizarIgualAoAntigoNasLetrasQueTratava(t *testing.T) {
	letras := "áàâãäéèêëíìîïóòôõöúùûüç"
	for _, r := range letras + strings.ToUpper(letras) {
		for _, f := range []string{"%c", "x%cy", "2,5 %c 3.7 %c."} {
			in := strings.ReplaceAll(f, "%c", string(r))
			if got, want := normalizar(in), normalizarAntigo(in); got != want {
				t.Errorf("normalizar(%q) = %q, antes dava %q", in, got, want)
			}
		}
	}
	for _, in := range []string{"Adicione 2,5 kg de AÇÚCAR à lista!", "10% de desconto, em 3x/6x", "a-b c.d 1.5,2", "", "  Água  ÀS 8h "} {
		if got, want := normalizar(in), normalizarAntigo(in); got != want {
			t.Errorf("normalizar(%q) = %q, antes dava %q", in, got, want)
		}
	}
}
