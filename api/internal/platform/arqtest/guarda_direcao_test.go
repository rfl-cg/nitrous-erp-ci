package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestNinguemEscolheADirecaoAMao reprova o literal "DESC" atribuído ou devolvido fora de platform/db (DUP-170) e também
// concatenado com o espaço na frente (DUP-173): a lista que ordena escolhe «ASC» ou «DESC» por db.Direcao(bool) ou
// db.DirecaoDe(texto) (ou por relatorios.Consulta.Direcao), que deixam entrar só essas duas palavras no SQL. Pega
// `dir = "DESC"`, `dir := "DESC"`, `var dir = "DESC"`, `return "DESC"`, `ord += " DESC"`, `ord + " DESC"` e `x = " DESC"`
// (o espaço em volta do literal não importa). Se a palavra tiver de ser escrita mesmo assim, `//dir:ok motivo` na linha ou
// na de cima.
//
// Limites (o que a guarda NÃO pega): «DESC» dentro de texto maior (`" ORDER BY x DESC"`, a coluna já com «DESC» no mapa),
// o campo de struct (`Dir: "DESC"`), o elemento de mapa ou de slice, o literal passado como argumento (`f(" DESC")`), o
// «desc» em minúsculas e a direção montada por fmt.Sprintf. Quem cai nesses casos passa por revisão, não por esta guarda.
func TestNinguemEscolheADirecaoAMao(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	var achados []string
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true, PularPrefixos: []string{"platform/db/"}}) {
		achados = append(achados, achadosDirecaoAMao(f)...)
	}
	for _, a := range achados {
		t.Error(a)
	}
}

// ehDesc diz se a expressão é o literal "DESC" (ou `DESC`), com ou sem espaço em volta (`" DESC"` das concatenações).
func ehDesc(e ast.Expr) bool {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return false
	}
	s, err := strconv.Unquote(l.Value)
	return err == nil && strings.TrimSpace(s) == "DESC"
}

// achadosDirecaoAMao devolve «arquivo:linha: msg» para cada "DESC" atribuído, declarado, devolvido ou concatenado sem
// `//dir:ok motivo`.
func achadosDirecaoAMao(f Fonte) []string {
	var out []string
	veja := func(e ast.Expr) {
		if ehDesc(e) && !Liberada(f, e.Pos(), "dir:ok") {
			out = append(out, Achado(f, e.Pos(), `"DESC" escrito à mão: use db.Direcao(desc) ou db.DirecaoDe(texto) (ou marque //dir:ok motivo)`))
		}
	}
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, e := range x.Rhs {
				veja(e)
			}
		case *ast.BinaryExpr: // `ord + " DESC"`; o `ord += " DESC"` já entra pelo AssignStmt
			if x.Op == token.ADD {
				veja(x.X)
				veja(x.Y)
			}
		case *ast.ReturnStmt:
			for _, e := range x.Results {
				veja(e)
			}
		case *ast.ValueSpec:
			for _, e := range x.Values {
				veja(e)
			}
		}
		return true
	})
	return out
}

func TestGuardaDaDirecaoReconhece(t *testing.T) {
	casos := []struct {
		nome, src string
		want      int
	}{
		{"atribuicao", "package p\nfunc f(d bool) string {\n\tdir := \"ASC\"\n\tif d {\n\t\tdir = \"DESC\"\n\t}\n\treturn dir\n}\n", 1},
		{"declaracao curta", "package p\nfunc f() string {\n\tdir := \"DESC\"\n\treturn dir\n}\n", 1},
		{"var", "package p\nvar dir = \"DESC\"\n", 1},
		{"return", "package p\nfunc f(d bool) string {\n\tif d {\n\t\treturn \"DESC\"\n\t}\n\treturn \"ASC\"\n}\n", 1},
		{"crua", "package p\nvar dir = `DESC`\n", 1},
		{"asc nao conta", "package p\nvar dir = \"ASC\"\n", 0},
		{"liberada na linha", "package p\nvar dir = \"DESC\" //dir:ok ordem fixa do extrato\n", 0},
		{"liberada acima", "package p\n//dir:ok ordem fixa do extrato\nvar dir = \"DESC\"\n", 0},
		{"sem motivo nao libera", "package p\nvar dir = \"DESC\" //dir:ok\n", 1},
		{"helper nao conta", "package p\nfunc f(d bool) string { return Direcao(d) }\nfunc Direcao(bool) string { return \"\" }\n", 0},
		{"espaco na frente", "package p\nvar dir = \" DESC\"\n", 1},
		{"mais igual", "package p\nfunc f(ord string, d bool) string {\n\tif d {\n\t\tord += \" DESC\"\n\t}\n\treturn ord\n}\n", 1},
		{"soma", "package p\nfunc f(ord string) string {\n\treturn \"ORDER BY \" + ord + \" DESC\"\n}\n", 1},
		{"soma com literal no comeco", "package p\nfunc f(ord string) string {\n\treturn \" DESC\" + ord\n}\n", 1},
		{"concatenada liberada", "package p\nfunc f(ord string) string {\n\treturn ord + \" DESC\" //dir:ok ordem fixa do extrato\n}\n", 0},
		{"concatenada sem motivo", "package p\nfunc f(ord string) string {\n\treturn ord + \" DESC\" //dir:ok\n}\n", 1},
		{"asc concatenado nao conta", "package p\nfunc f(ord string) string {\n\treturn ord + \" ASC\"\n}\n", 0},
		{"texto maior nao conta", "package p\nvar dir = \" ORDER BY x DESC\"\n", 0},
		{"campo de struct nao e pego", "package p\ntype T struct{ Dir string }\nvar t = T{Dir: \"DESC\"}\n", 0},
		{"argumento nao e pego", "package p\nfunc g(string) {}\nfunc f() { g(\" DESC\") }\n", 0},
		{"mapa nao e pego", "package p\nvar m = map[string]string{\"d\": \"DESC\"}\n", 0},
	}
	for _, c := range casos {
		if got := achadosDirecaoAMao(Plantada(t, c.nome+".go", c.src)); len(got) != c.want {
			t.Errorf("%s: %d achados (%v), queria %d", c.nome, len(got), got, c.want)
		}
	}
}
