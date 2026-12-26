package arquitetura

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-100: e-mail é validado num lugar só, texto.EmailValido (e gravado com texto.NormalizarEmail). Fora de platform/texto e
// platform/mail (que monta e lê cabeçalhos de mensagem), ninguém importa net/mail nem chama ParseAddress, e ninguém valida
// e-mail com strings.Contains(x, "@"), que aceita «a@b», «Fulano <a@b>» e quebra de linha. Os testes ficam de fora.
var (
	reNetMail     = regexp.MustCompile(`"net/mail"|\bParseAddress(List)?\(|\bAddressParser\b`)
	reArrobaSolta = regexp.MustCompile(`strings\.Contains(Rune|Any)?\([^()\n]*,\s*("@"|'@')\)`)
)

// excecoesEmail libera um arquivo com a contagem exata de achados e o motivo.
var excecoesEmail = map[string]arqtest.Excecao{
	"internal/platform/httpapi/suporte_ocultar.go": {N: 2, Motivo: "não valida: qualquer texto com @ é mascarado ou recusado para o suporte, até o que não é e-mail válido (CD-17)"},
}

func TestArquiteturaEmailValidadoNumLugarSo(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{
		Pastas:        []string{"internal", "cmd"},
		PularPrefixos: []string{"internal/platform/texto/", "internal/platform/mail/"},
		SemParse:      true,
	})
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, a := range achadosEmail(fontes) {
		achou[a.rel]++
		msgs[a.rel] = append(msgs[a.rel], a.msg)
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, excecoesEmail) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

type achadoEmail struct{ rel, msg string }

func achadosEmail(fontes []arqtest.Fonte) []achadoEmail {
	var out []achadoEmail
	for _, f := range fontes {
		for i, l := range bytes.Split(f.Texto, []byte("\n")) {
			onde := f.Rel + ":" + strconv.Itoa(i+1) + ": "
			if reNetMail.Match(l) {
				out = append(out, achadoEmail{f.Rel, onde + "net/mail fora de platform/texto e platform/mail: valide com texto.EmailValido (DUP-100)"})
			}
			if reArrobaSolta.Match(l) {
				out = append(out, achadoEmail{f.Rel, onde + `strings.Contains(x, "@") não valida e-mail: use texto.EmailValido (DUP-100)`})
			}
		}
	}
	return out
}

// TestGuardaDoEmailPegaCasos prova que a guarda reprova os fontes plantados e deixa passar o uso certo.
func TestGuardaDoEmailPegaCasos(t *testing.T) {
	casos := []struct {
		nome, src string
		quer      int
	}{
		{"import de net/mail", "package p\nimport \"net/mail\"\nvar _ = mail.Header{}\n", 1},
		{"ParseAddress com apelido", "package p\nimport netmail \"net/mail\"\nfunc f(s string) bool {\n\t_, err := netmail.ParseAddress(s)\n\treturn err == nil\n}\n", 2},
		{"Contains com arroba", "package p\nfunc f(s string) bool { return strings.Contains(s, \"@\") }\n", 1},
		{"ContainsRune com arroba", "package p\nfunc f(s string) bool { return !strings.ContainsRune(fo.Email, '@') }\n", 1},
		{"Contains de campo com arroba", "package p\nfunc f() bool { return !strings.Contains(fo.Email, \"@\") }\n", 1},
		{"texto.EmailValido passa", "package p\nfunc f(s string) bool { return texto.EmailValido(s) }\n", 0},
		{"Contains de outro texto passa", "package p\nfunc f(s string) bool { return strings.Contains(s, \".\") }\n", 0},
	}
	for _, c := range casos {
		if got := len(achadosEmail([]arqtest.Fonte{arqtest.Plantada(t, "x.go", c.src)})); got != c.quer {
			t.Errorf("%s: achados = %d, queria %d", c.nome, got, c.quer)
		}
	}
}
