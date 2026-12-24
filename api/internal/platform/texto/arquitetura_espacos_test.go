package texto

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// juntaEspacosPermitidos lista, com a contagem exata, quem pode juntar Fields fora de platform/texto.
var juntaEspacosPermitidos = map[string]arqtest.Excecao{
	"fiscal/sefaz/assinatura.go": {N: 1, Motivo: "semEspacos junta com \"\" (tira todos os espaços do certificado em base64), não com um espaço"},
}

// TestNinguemJuntaEspacosNaMao reprova, fora de platform/texto, juntar os campos de strings.Fields (DUP-102): quem junta
// espaços usa texto.Espacos, e quem precisa de uma linha só usa texto.UmaLinha. Os testes ficam de fora.
func TestNinguemJuntaEspacosNaMao(t *testing.T) {
	for _, msg := range guardaJuntaEspacos(t, filepath.Join("..", "..")) { // api/internal
		t.Error(msg)
	}
}

func guardaJuntaEspacos(t testing.TB, raiz string) []string {
	achou := map[string]int{}
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/texto/"}}) {
		if n := contaJuntaEspacos(src); n > 0 {
			achou[src.Rel] = n
		}
	}
	var erros []string
	for _, rel := range arqtest.ConfereExcecoes(t, achou, juntaEspacosPermitidos) {
		erros = append(erros, rel+": strings.Join(strings.Fields(...)) na mão: use texto.Espacos ou texto.UmaLinha (ou justifique em juntaEspacosPermitidos)")
	}
	return erros
}

// contaJuntaEspacos conta, no arquivo, as junções de Fields: strings.Join(strings.Fields(x), sep) e strings.Join(v, sep) em que
// v é local, tem uma única escrita (`v := strings.Fields(...)` ou `var v = strings.Fields(...)`) e não é escrita por índice nem fatia entre essa atribuição e o
// Join (`words[i] = …` e `t = t[1:]` são os passos legítimos e passam). A variável é a declaração (o objeto que o parser
// resolve), não o nome: duas `f := strings.Fields(x)` em blocos irmãos são duas variáveis e contam duas vezes. O nome do
// pacote sai dos imports do próprio arquivo, então `import s "strings"` não escapa, nem um segundo nome para o mesmo pacote.
func contaJuntaEspacos(f arqtest.Fonte) int {
	nomes := arqtest.NomesImport(f.Arquivo, "strings", "strings")
	if len(nomes) == 0 {
		return 0
	}
	n := 0
	for _, d := range f.Arquivo.Decls {
		var escopo ast.Node
		switch x := d.(type) {
		case *ast.FuncDecl:
			if x.Body == nil {
				continue
			}
			escopo = x.Body
		case *ast.GenDecl:
			escopo = x
		default:
			continue
		}
		ast.Inspect(escopo, func(nd ast.Node) bool {
			if c, ok := nd.(*ast.CallExpr); ok && juntaDeFields(c, nomes, escopo) {
				n++
			}
			return true
		})
	}
	return n
}

// juntaDeFields diz se c é strings.Join(x, sep) com x = strings.Fields(...) ou x = uma variável do escopo que veio só de Fields.
func juntaDeFields(c *ast.CallExpr, nomes []string, escopo ast.Node) bool {
	if !arqtest.EhSeletorDe(c.Fun, nomes, "Join") || len(c.Args) != 2 {
		return false
	}
	switch a := c.Args[0].(type) {
	case *ast.CallExpr:
		return arqtest.EhSeletorDe(a.Fun, nomes, "Fields")
	case *ast.Ident:
		return variavelDeFields(a, nomes, escopo, c.Pos())
	}
	return false
}

// variavelDeFields diz se a variável de id tem uma única escrita no escopo, a definição `id := strings.Fields(...)` ou
// `var id = strings.Fields(...)`, e nada a escreve por índice, fatia ou endereço entre essa definição e o Join (joinPos). A
// variável é o objeto da declaração (id.Obj): outra variável com o mesmo nome em outro bloco não conta como escrita desta.
// id.Obj só vem preenchido porque arqtest.Fontes e arqtest.Plantada analisam sem parser.SkipObjectResolution; sem ele a
// guarda não acharia nenhuma variável (e o caso plantado reprovaria).
func variavelDeFields(id *ast.Ident, nomes []string, escopo ast.Node, joinPos token.Pos) bool {
	obj := id.Obj
	if obj == nil || obj.Kind != ast.Var {
		return false
	}
	escritas := 0
	var valor ast.Expr // o lado direito da definição, se a única escrita for uma definição de um nome só
	var fimDef token.Pos
	ast.Inspect(escopo, func(nd ast.Node) bool {
		switch x := nd.(type) {
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				if mesmaVariavel(l, obj) {
					escritas++
					valor = nil
					if x.Tok == token.DEFINE && len(x.Rhs) == 1 {
						valor, fimDef = x.Rhs[0], x.End()
					}
				}
			}
		case *ast.RangeStmt:
			if mesmaVariavel(x.Key, obj) || mesmaVariavel(x.Value, obj) {
				escritas++
			}
		case *ast.ValueSpec:
			for _, n := range x.Names {
				if n.Obj == obj {
					escritas++
					valor = nil
					if len(x.Names) == 1 && len(x.Values) == 1 {
						valor, fimDef = x.Values[0], x.End()
					}
				}
			}
		}
		return true
	})
	if escritas != 1 || valor == nil {
		return false
	}
	call, ok := valor.(*ast.CallExpr)
	if !ok || !arqtest.EhSeletorDe(call.Fun, nomes, "Fields") {
		return false
	}
	return !escritaEntre(escopo, obj, fimDef, joinPos)
}

// mesmaVariavel diz se e é um identificador da variável obj.
//
//lint:ignore SA1019 a guarda é sintática (sem go/types): ast.Object liga o uso à declaração dentro do mesmo arquivo
func mesmaVariavel(e ast.Expr, obj *ast.Object) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Obj == obj
}

// escritaEntre diz se, entre ini e fim, a variável obj é escrita por índice ou fatia à esquerda de `=`, ou tem o endereço tomado.
//
//lint:ignore SA1019 a guarda é sintática (sem go/types): ast.Object liga o uso à declaração dentro do mesmo arquivo
func escritaEntre(escopo ast.Node, obj *ast.Object, ini, fim token.Pos) bool {
	achou := false
	ast.Inspect(escopo, func(nd ast.Node) bool {
		if achou || nd == nil {
			return false
		}
		if nd.Pos() < ini || nd.End() > fim {
			return true
		}
		switch x := nd.(type) {
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				if mesmaVariavel(base(l), obj) {
					achou = true
				}
			}
		case *ast.UnaryExpr:
			if x.Op == token.AND && mesmaVariavel(base(x.X), obj) {
				achou = true
			}
		}
		return true
	})
	return achou
}

// base devolve a expressão por trás de índice, fatia e parênteses (v[i], v[1:], (v)).
func base(e ast.Expr) ast.Expr {
	for {
		switch x := e.(type) {
		case *ast.IndexExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		default:
			return e
		}
	}
}

// TestGuardaDeEspacosPegaCopia prova que a guarda funciona: as cópias plantadas (em um passo, em dois passos, com o pacote
// importado com outro nome) são reprovadas; os passos legítimos e a exceção passam; platform/texto fica de fora.
func TestGuardaDeEspacosPegaCopia(t *testing.T) {
	dir := t.TempDir()
	fontes := map[string]string{
		"pkg/copia.go":               "package pkg\nimport \"strings\"\nfunc f(s string) string { return strings.Join(strings.Fields(s), \" \") }\n",
		"pkg/dois_passos.go":         "package pkg\nimport \"strings\"\nfunc g(s string) string {\n\tcampos := strings.Fields(s)\n\treturn strings.Join(campos, \" \")\n}\n",
		"pkg/alias.go":               "package pkg\nimport s \"strings\"\nfunc h(x string) string { return s.Join(s.Fields(x), \" \") }\n",
		"pkg/alias_dois_passos.go":   "package pkg\nimport s \"strings\"\nfunc k(x string) string {\n\tp := s.Fields(x)\n\treturn s.Join(p, \" \")\n}\n",
		"pkg/legitimos.go":           "package pkg\nimport \"strings\"\nfunc titulo(s string) string {\n\twords := strings.Fields(s)\n\tfor i, w := range words {\n\t\twords[i] = strings.ToUpper(w)\n\t}\n\treturn strings.Join(words, \" \")\n}\nfunc limpa(s string) string {\n\tt := strings.Fields(s)\n\tfor len(t) > 0 && t[0] == \"a\" {\n\t\tt = t[1:]\n\t}\n\treturn strings.Join(t, \" \")\n}\nfunc acrescenta(s string) string {\n\tf := strings.Fields(s)\n\tf = append(f, \"x\")\n\treturn strings.Join(f, \" \")\n}\n",
		"pkg/sombra.go":              "package pkg\nimport \"strings\"\nfunc sombra(x string) (string, string) {\n\tvar a, b string\n\t{\n\t\tf := strings.Fields(x)\n\t\ta = strings.Join(f, \" \")\n\t}\n\t{\n\t\tf := strings.Fields(x)\n\t\tb = strings.Join(f, \" \")\n\t}\n\treturn a, b\n}\n",
		"platform/texto/x.go":        "package texto\nimport \"strings\"\nfunc g(s string) string { return strings.Join(strings.Fields(s), \" \") }\n",
		"fiscal/sefaz/assinatura.go": "package sefaz\nimport \"strings\"\nfunc semEspacos(s string) string { return strings.Join(strings.Fields(s), \"\") }\n",
	}
	for rel, src := range fontes {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	erros := guardaJuntaEspacos(t, dir)
	esperados := []string{"pkg/alias.go", "pkg/alias_dois_passos.go", "pkg/copia.go", "pkg/dois_passos.go", "pkg/sombra.go"}
	if len(erros) != len(esperados) {
		t.Fatalf("esperava %d reprovações (%v), veio %v", len(esperados), esperados, erros)
	}
	for i, rel := range esperados {
		if len(erros[i]) < len(rel) || erros[i][:len(rel)] != rel {
			t.Errorf("reprovação %d: esperava %s, veio %s", i, rel, erros[i])
		}
	}
}

// TestGuardaDeEspacosContaPorVariavel prova que a contagem de escritas é por variável (declaração), não por nome: duas
// `f := strings.Fields(x)` em blocos irmãos, cada uma seguida de Join, são duas junções; e a escrita de uma `f` de outro bloco
// não esconde a outra, enquanto a reescrita da mesma variável continua passando. Também: o pacote importado com dois nomes
// e a definição com `var p = strings.Fields(x)`.
func TestGuardaDeEspacosContaPorVariavel(t *testing.T) {
	casos := []struct {
		nome, src string
		quer      int
	}{
		{"irmãos sombreados", "package pkg\nimport \"strings\"\nfunc g(x string) (a, b string) {\n\t{\n\t\tf := strings.Fields(x)\n\t\ta = strings.Join(f, \" \")\n\t}\n\t{\n\t\tf := strings.Fields(x)\n\t\tb = strings.Join(f, \" \")\n\t}\n\treturn\n}\n", 2},
		{"externa e interna", "package pkg\nimport \"strings\"\nfunc g(x string) (a, b string) {\n\tf := strings.Fields(x)\n\tif x != \"\" {\n\t\tf := strings.Fields(x)\n\t\ta = strings.Join(f, \" \")\n\t}\n\tb = strings.Join(f, \" \")\n\treturn\n}\n", 2},
		{"outra f reescrita", "package pkg\nimport \"strings\"\nfunc g(x string) (a, b string) {\n\t{\n\t\tf := strings.Fields(x)\n\t\tf = f[1:]\n\t\ta = strings.Join(f, \" \")\n\t}\n\t{\n\t\tf := strings.Fields(x)\n\t\tb = strings.Join(f, \" \")\n\t}\n\treturn\n}\n", 1},
		{"segundo nome do pacote", "package pkg\nimport (\n\t\"strings\"\n\ts \"strings\"\n)\nfunc g(x string) string { _ = strings.ToUpper(x); return s.Join(s.Fields(x), \" \") }\n", 1},
		{"segundo nome, dois passos", "package pkg\nimport (\n\t\"strings\"\n\ts \"strings\"\n)\nfunc g(x string) string {\n\tp := strings.Fields(x)\n\treturn s.Join(p, \" \")\n}\n", 1},
		{"var com valor", "package pkg\nimport \"strings\"\nfunc g(x string) string {\n\tvar p = strings.Fields(x)\n\treturn strings.Join(p, \" \")\n}\n", 1},
		{"var com tipo e valor", "package pkg\nimport \"strings\"\nfunc g(x string) string {\n\tvar p []string = strings.Fields(x)\n\treturn strings.Join(p, \" \")\n}\n", 1},
		{"var reescrita", "package pkg\nimport \"strings\"\nfunc g(x string) string {\n\tvar p = strings.Fields(x)\n\tp = p[1:]\n\treturn strings.Join(p, \" \")\n}\n", 0},
		{"var sem valor", "package pkg\nimport \"strings\"\nfunc g(x string) string {\n\tvar p []string\n\tp = strings.Fields(x)\n\treturn strings.Join(p, \" \")\n}\n", 0},
		{"mesma f reescrita", "package pkg\nimport \"strings\"\nfunc g(x string) string {\n\tf := strings.Fields(x)\n\tf = f[1:]\n\treturn strings.Join(f, \" \")\n}\n", 0},
	}
	for _, c := range casos {
		if got := contaJuntaEspacos(arqtest.Plantada(t, "x.go", c.src)); got != c.quer {
			t.Errorf("%s: %d junções, quer %d", c.nome, got, c.quer)
		}
	}
}
