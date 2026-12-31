package arquitetura

import (
	"go/ast"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-164: «onde o e-mail é validado» tem uma resposta só, texto.EmailValido. Uma função com esse jeito de nome declarada em
// outro pacote (EmailValido, ValidarEmail, ehEmail) faz o git grep misturar sentidos; quem confere outra coisa (o modo da
// preferência de aviso, por exemplo) dá nome que diga o quê (ModoEmailValido). Libera com `//texto:ok motivo`. Testes de fora.
const (
	marcadorTexto = "//texto:ok"
	pastaTexto    = "internal/platform/texto/" // a casa de texto.EmailValido
)

var reNomeValidaEmail = regexp.MustCompile(`^(?i:EmailValido|ValidarEmail|ehEmail)$`)

// declaracoesDeEmail devolve as funções e métodos declarados no arquivo cujo nome é um dos de validar e-mail, sem a liberação.
func declaracoesDeEmail(f arqtest.Fonte) []string {
	if strings.HasPrefix(f.Rel, pastaTexto) {
		return nil
	}
	var out []string
	for _, d := range f.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || !reNomeValidaEmail.MatchString(fn.Name.Name) || arqtest.Liberada(f, fn.Pos(), marcadorTexto) {
			continue
		}
		out = append(out, arqtest.Achado(f, fn.Pos(), "func "+fn.Name.Name+" fora de platform/texto: valide e-mail com texto.EmailValido, ou dê nome que diga o que confere (ex.: ModoEmailValido), ou marque //texto:ok motivo (DUP-164)"))
	}
	return out
}

func TestArquiteturaSoTextoDeclaraEmailValido(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{
		Pastas:      []string{"internal", "cmd"},
		Comentarios: true,
	})
	for _, f := range fontes {
		for _, m := range declaracoesDeEmail(f) {
			t.Error(m)
		}
	}
}

// TestGuardaDeNomeDeEmailPegaCasos prova que a guarda reprova a terceira função e deixa passar as de nome claro.
func TestGuardaDeNomeDeEmailPegaCasos(t *testing.T) {
	casos := []struct {
		nome, rel, src string
		quer           int
	}{
		{"EmailValido de platform/texto passa", pastaTexto + "email.go", "package p\nfunc EmailValido(s string) bool { return true }\n", 0},
		{"EmailValido de outro pacote reprova", "x.go", "package p\nfunc EmailValido(s string) bool { return true }\n", 1},
		{"ModoEmailValido passa", "x.go", "package p\nfunc ModoEmailValido(v string) bool { return v == \"nunca\" }\n", 0},
		{"ValidarEmail reprova", "x.go", "package p\nfunc ValidarEmail(s string) error { return nil }\n", 1},
		{"ehEmail reprova", "x.go", "package p\nfunc ehEmail(s string) bool { return true }\n", 1},
		{"método EmailValido reprova", "x.go", "package p\nfunc (x T) EmailValido() bool { return true }\n", 1},
		{"chamada não é declaração", "x.go", "package p\nfunc f(s string) bool { return texto.EmailValido(s) }\n", 0},
		{"liberada com motivo", "x.go", "package p\n//texto:ok confere o modo, não o endereço\nfunc EmailValido(s string) bool { return true }\n", 0},
		{"liberada sem motivo reprova", "x.go", "package p\n//texto:ok\nfunc EmailValido(s string) bool { return true }\n", 1},
	}
	for _, c := range casos {
		if got := len(declaracoesDeEmail(arqtest.Plantada(t, c.rel, c.src))); got != c.quer {
			t.Errorf("%s: achados = %d, queria %d", c.nome, got, c.quer)
		}
	}
}
