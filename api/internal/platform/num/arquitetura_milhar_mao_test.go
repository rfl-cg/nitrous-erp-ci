package num

import (
	"go/ast"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-248: «1.234,56» lido à mão (tira os pontos de milhar e troca a vírgula por ponto) tem regra própria em cada arquivo e
// aceita milhar mal posto («1.2,3» vira 12,3). Fora de platform/num, ninguém escreve `ReplaceAll(ReplaceAll(s, ".", ""), ",", ".")`,
// (na mesma expressão): formato brasileiro é num.Texto/num.Normalizar; texto
// que pode vir em português ou em inglês é num.TextoMisto. As exceções têm regra própria e a contagem exata.
var milharAMaoPermitido = map[string]arqtest.Excecao{
	"bancos/api/sicoob.go": {N: 1, Motivo: "valor do histórico do Sicoob, já casado por regex (valorHistoricoRe) no formato «1.234,56»"},
}

func TestArquitetura_MilharAMaoSoEmNum(t *testing.T) {
	achou := map[string]int{}
	msgs := map[string][]string{}
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/num/"}}) {
		for _, m := range achadosMilharAMao(f) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], m)
		}
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, milharAMaoPermitido) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

const dicaMilharAMao = "tira os pontos e troca a vírgula por ponto à mão (aceita milhar mal posto): use num.Texto/num.Normalizar (formato brasileiro) ou num.TextoMisto (português ou inglês) — DUP-248"

// achadosMilharAMao acha a troca «,» → «.» aplicada, na mesma expressão, a um texto de que os «.» acabaram de sair. A forma em
// duas linhas (a variável sem os pontos, depois a troca) fica de fora de propósito: sem fluxo de controle, a guarda confundiria
// o milhar que só sai quando a regex confere (conversa/parser.go) com a troca à mão.
func achadosMilharAMao(f arqtest.Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || !virgulaPorPonto(c) {
			return true
		}
		if r, ok := semTrim(c.Args[0]); ok && tiraPonto(r) {
			out = append(out, arqtest.Achado(f, c.Pos(), dicaMilharAMao))
		}
		return true
	})
	return out
}

func tiraPonto(r *ast.CallExpr) bool {
	return len(r.Args) >= 3 && (chamada(r, "strings", "ReplaceAll") || chamada(r, "strings", "Replace")) && literal(r.Args[1]) == "." && literal(r.Args[2]) == ""
}

// A guarda vê a troca aninhada (com Trim no meio) e deixa passar o que não tira os pontos antes.
func TestArquitetura_MilharAMaoSoEmNum_Plantado(t *testing.T) {
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"aninhada", `_ = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")`, 1},
		{"aninhada com Replace e Trim", `_ = strings.Replace(strings.TrimSpace(strings.Replace(s, ".", "", -1)), ",", ".", 1)`, 1},
		{"em duas linhas não é visto (limite conhecido)", "t := strings.ReplaceAll(s, \".\", \"\")\n\t_ = strings.ReplaceAll(t, \",\", \".\")", 0},
		{"só a vírgula", `_ = strings.ReplaceAll(s, ",", ".")`, 0},
		{"só os pontos", `_ = strings.ReplaceAll(s, ".", "")`, 0},
		{"em comentário não conta", `// _ = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")`, 0},
		{"no texto não conta", "_ = `strings.ReplaceAll(strings.ReplaceAll(s, \".\", \"\"), \",\", \".\")`", 0},
	}
	for _, c := range casos {
		f := arqtest.Plantada(t, "plantada.go", "package x\nimport \"strings\"\nfunc f(s string) {\n\t"+c.corpo+"\n}\n")
		if got := len(achadosMilharAMao(f)); got != c.quer {
			t.Errorf("%s: achou %d, quer %d", c.nome, got, c.quer)
		}
	}
	// a exceção sem motivo e a de contagem errada reprovam (a lista não fica velha)
	tb := &tbRegistra{TB: t}
	arqtest.ConfereExcecoes(tb, map[string]int{"x.go": 2}, map[string]arqtest.Excecao{"x.go": {N: 1, Motivo: strings.Repeat("m", 3)}})
	if tb.erros == 0 {
		t.Error("a exceção com contagem diferente devia reprovar")
	}
}
