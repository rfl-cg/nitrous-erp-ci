package arqtest

import (
	"go/ast"
	"go/token"
	"strconv"
	"testing"
)

// Literal é a guarda de «frase escrita à mão» (DUP-217): cada frase da tabela tem dono (uma constante ou um helper) e quem a
// escreve como literal fora do dono é reprovado, com a dica do que usar no lugar. `Marcador motivo` na linha do literal ou na de
// cima libera uma exceção; marcador sem motivo também reprova. É o corpo comum das guardas de conta desconectada (DUP-205), de
// quantidade/valor/preço positivo (DUP-201/206) e das frases da data (DUP-213); a próxima guarda de frase só preenche a tabela.
//
// Limites: só o literal inteiro é visto (a frase montada por Sprintf ou por concatenação passa) e comentário não é literal.
type Literal struct {
	// Frases mapeia o texto exato do literal para a dica de «o que usar no lugar» (a mensagem do achado).
	Frases map[string]string
	// Marcador libera uma exceção com motivo, ex.: `//data:ok`.
	Marcador string
	// PularPrefixos são as pastas (ou o arquivo) do dono, relativas à raiz, onde a frase pode ser escrita.
	PularPrefixos []string
	// Dono diz onde a frase mora; vale para as frases da tabela sem dica própria («use <Dono>…»).
	Dono string
}

// Achados devolve «arquivo:linha: dica» para cada literal de uma das frases sem `Marcador motivo`, e para cada `Marcador` sem motivo.
func (g Literal) Achados(f Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		l, ok := n.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(l.Value)
		if err != nil {
			return true
		}
		if dica, ehFrase := g.Frases[s]; ehFrase && !Liberada(f, l.Pos(), g.Marcador) {
			if dica == "" {
				dica = "frase escrita manualmente: use " + g.Dono + ", ou marque " + g.Marcador + " motivo"
			}
			out = append(out, Achado(f, l.Pos(), dica))
		}
		return true
	})
	for _, p := range SemMotivo(f.Fset, f.Arquivo, g.Marcador) {
		out = append(out, Achado(f, p, "`"+g.Marcador+"` sem motivo"))
	}
	return out
}

// Varrer percorre api/internal (a raiz dada) e reprova cada achado. Arquivos de teste ficam de fora: eles conferem o texto que sai.
func (g Literal) Varrer(t testing.TB, raiz string) {
	t.Helper()
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true, PularPrefixos: g.PularPrefixos}) {
		for _, a := range g.Achados(f) {
			t.Error(a)
		}
	}
}

// Caso é um trecho plantado dentro de uma função e quantos achados a guarda deve dar nele.
type Caso struct {
	Nome, Corpo string
	Quer        int
}

// CasosDoLiteral prova a guarda g com os casos fixos (a constante passa, o comentário não é literal, o marcador com motivo vale na
// linha e na de cima, sem motivo reprova nos dois, longe não vale) sobre `frase`, mais os `extras` próprios do pacote.
func CasosDoLiteral(t *testing.T, g Literal, frase string, extras ...Caso) {
	t.Helper()
	lit := strconv.Quote(frase)
	casos := []Caso{
		{"texto no comentário não é literal", "// " + lit + "\n_ = 1", 0},
		{"exceção com motivo na mesma linha", "_ = " + lit + " " + g.Marcador + " texto citado do contrato externo", 0},
		{"exceção com motivo na linha de cima", g.Marcador + " texto citado do contrato externo\n_ = " + lit, 0},
		{"exceção sem motivo reprova nos dois", g.Marcador + "\n_ = " + lit, 2},
		{"exceção longe do literal não é válida", g.Marcador + " motivo\n\n\n_ = " + lit, 1},
	}
	for _, c := range append(casos, extras...) {
		src := "package p\nfunc f() {\n" + c.Corpo + "\n}\n"
		if achados := g.Achados(Plantada(t, "x.go", src)); len(achados) != c.Quer {
			t.Errorf("%s: achados = %d, queria %d (%v)", c.Nome, len(achados), c.Quer, achados)
		}
	}
}
