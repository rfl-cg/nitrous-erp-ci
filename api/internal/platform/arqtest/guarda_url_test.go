package arqtest

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// esquemaHTTP diz se e é o literal "http" ou "https" (a conferência de esquema de endereço que só platform/rede faz).
func esquemaHTTP(e ast.Expr) bool {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return false
	}
	s, err := strconv.Unquote(l.Value)
	return err == nil && (s == "http" || s == "https")
}

// embrulhos são as funções de `strings` que só mudam a forma do texto: `strings.ToLower(u.Scheme)` continua sendo o esquema.
var embrulhos = map[string]bool{"ToLower": true, "ToUpper": true, "TrimSpace": true}

// desembrulhar tira `strings.ToLower`/`ToUpper`/`TrimSpace` (e parênteses) de volta de e, quantas vezes houver.
func desembrulhar(e ast.Expr) ast.Expr {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || !embrulhos[sel.Sel.Name] || len(x.Args) != 1 {
				return e
			}
			e = x.Args[0]
		default:
			return e
		}
	}
}

// ehScheme diz se e é `<expr>.Scheme`, com ou sem `strings.ToLower`/`ToUpper`/`TrimSpace` em volta.
func ehScheme(e ast.Expr) bool {
	sel, ok := desembrulhar(e).(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Scheme"
}

// prefixoHTTP diz se e é o literal usado para olhar o começo de um endereço: "http", "https", "http://" ou "https://".
func prefixoHTTP(e ast.Expr) bool {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return false
	}
	s, err := strconv.Unquote(l.Value)
	if err != nil {
		return false
	}
	switch strings.ToLower(s) {
	case "http", "https", "http://", "https://":
		return true
	}
	return false
}

// esquemasGuardados devolve os nomes que, em fn, recebem `<expr>.Scheme` (`esq := u.Scheme`, `esq = strings.ToLower(u.Scheme)`,
// `var esq = u.Scheme`, `esq, host := u.Scheme, u.Host`). Só olha dentro da mesma declaração (função de topo ou função anônima de
// pacote, `var f = func(...) {...}`); não segue chamadas, retornos nem campos de struct.
func esquemasGuardados(fn ast.Node) map[string]bool {
	nomes := map[string]bool{}
	marca := func(lhs, rhs []ast.Expr) {
		if len(lhs) != len(rhs) {
			return
		}
		for i := range lhs {
			if id, ok := lhs[i].(*ast.Ident); ok && id.Name != "_" && ehScheme(rhs[i]) {
				nomes[id.Name] = true
			}
		}
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE || n.Tok == token.ASSIGN {
				marca(n.Lhs, n.Rhs)
			}
		case *ast.ValueSpec:
			ids := make([]ast.Expr, len(n.Names))
			for i, id := range n.Names {
				ids[i] = id
			}
			marca(ids, n.Values)
		}
		return true
	})
	return nomes
}

// urlNaMao devolve «arquivo:linha: msg» para cada conferência do esquema de um endereço feita à mão em f e não liberada por
// `//url:ok motivo` (DUP-232, QUAL-45). Reprova:
//   - `u.Scheme == "https"` e `!= "http"`, com ou sem `strings.ToLower`/`ToUpper`/`TrimSpace` em volta;
//   - `switch u.Scheme { case "https": … }` e `strings.EqualFold(u.Scheme, "https")`;
//   - o esquema guardado numa variável da mesma função, de topo ou anônima de pacote (`esq := u.Scheme` … `esq != "https"`), nas mesmas três formas;
//   - `strings.HasPrefix(x, "https://")`, `"http://"`, `"https"` ou `"http"` (também com `strings.ToLower(x)`), salvo `x` literal.
//
// Quem valida um endereço que veio de fora usa rede.ValidarURL (e rede.EhHTTP/EhHTTPS para olhar o esquema de um endereço já
// validado). Atribuir ou montar (`url.URL{Scheme: "https"}`, `u.Scheme = "https"`, `u.Scheme + "://"`) não é conferir e passa.
func urlNaMao(f Fonte) []string {
	var achados []string
	achar := func(pos token.Pos, como string) {
		if !Liberada(f, pos, "url:ok") {
			achados = append(achados, Achado(f, pos, "o esquema do endereço foi conferido à mão ("+como+"): use rede.ValidarURL (platform/rede) ou escreva `//url:ok motivo` (DUP-232)"))
		}
	}
	varrer := func(raiz ast.Node, vars map[string]bool) {
		// esquema: é `<expr>.Scheme` (desembrulhado) ou uma variável que o recebeu.
		esquema := func(e ast.Expr) bool {
			if ehScheme(e) {
				return true
			}
			id, ok := desembrulhar(e).(*ast.Ident)
			return ok && vars[id.Name]
		}
		ast.Inspect(raiz, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BinaryExpr:
				if (n.Op == token.EQL || n.Op == token.NEQ) && ((esquema(n.X) && esquemaHTTP(n.Y)) || (esquema(n.Y) && esquemaHTTP(n.X))) {
					achar(n.Pos(), "comparação com \"http\" ou \"https\"")
				}
			case *ast.SwitchStmt:
				if n.Tag == nil || !esquema(n.Tag) {
					return true
				}
				for _, c := range n.Body.List {
					cc, _ := c.(*ast.CaseClause)
					for _, e := range cc.List {
						if esquemaHTTP(e) {
							achar(e.Pos(), "`switch` no esquema")
						}
					}
				}
			case *ast.CallExpr:
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if !ok || len(n.Args) != 2 {
					return true
				}
				switch sel.Sel.Name {
				case "EqualFold":
					if (esquema(n.Args[0]) && esquemaHTTP(n.Args[1])) || (esquema(n.Args[1]) && esquemaHTTP(n.Args[0])) {
						achar(n.Pos(), "`EqualFold` no esquema")
					}
				case "HasPrefix":
					if _, lit := desembrulhar(n.Args[0]).(*ast.BasicLit); !lit && prefixoHTTP(n.Args[1]) {
						achar(n.Pos(), "`HasPrefix` com \"http\" ou \"https://\"")
					}
				}
			}
			return true
		})
	}
	for _, d := range f.Arquivo.Decls {
		// Cada declaração tem o seu escopo: função de topo ou `var f = func(...)` de pacote.
		varrer(d, esquemasGuardados(d))
	}
	for _, p := range SemMotivo(f.Fset, f.Arquivo, "url:ok") {
		achados = append(achados, Achado(f, p, "`//url:ok` sem motivo (DUP-232)"))
	}
	return achados
}

func TestGuardaURLNaMaoReconheceOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"== https", "package x\nfunc f(u U) bool {\n\treturn u.Scheme == \"https\"\n}\n", 1},
		{"!= http", "package x\nfunc f(u U) bool {\n\treturn u.Scheme != \"http\"\n}\n", 1},
		{"literal antes", "package x\nfunc f(u U) bool {\n\treturn \"https\" == u.Scheme\n}\n", 1},
		{"campo composto", "package x\nfunc f(a A) bool {\n\treturn a.URL.Scheme == \"https\"\n}\n", 1},
		{"dois na mesma condição", "package x\nfunc f(u U) bool {\n\treturn u.Scheme != \"http\" && u.Scheme != \"https\"\n}\n", 2},
		{"switch", "package x\nfunc f(u U) {\n\tswitch u.Scheme {\n\tcase \"http\", \"https\":\n\t}\n}\n", 2},
		{"switch sem esquema", "package x\nfunc f(u U) {\n\tswitch u.Host {\n\tcase \"https\":\n\t}\n}\n", 0},
		{"EqualFold", "package x\nfunc f(u U) bool {\n\treturn strings.EqualFold(u.Scheme, \"https\")\n}\n", 1},
		{"outro esquema (ftp, bearer)", "package x\nfunc f(u U) bool {\n\treturn u.Scheme == \"ftp\" || u.Scheme == \"bearer\"\n}\n", 0},
		{"comparar dois esquemas", "package x\nfunc f(a, b U) bool {\n\treturn a.Scheme != b.Scheme\n}\n", 0},
		{"montar não é conferir", "package x\nvar u = url.URL{Scheme: \"https\", Host: \"a.com\"}\nfunc f(u U) string {\n\tu.Scheme = \"https\"\n\treturn u.Scheme + \"://\" + u.Host\n}\n", 0},
		{"só em comentário ou texto", "package x\n// u.Scheme == \"https\"\nvar s = `u.Scheme == \"https\"`\n", 0},
		{"ToLower no esquema", "package x\nfunc f(u U) bool {\n\treturn strings.ToLower(u.Scheme) == \"https\"\n}\n", 1},
		{"TrimSpace e ToUpper aninhados", "package x\nfunc f(u U) bool {\n\treturn strings.ToUpper(strings.TrimSpace(u.Scheme)) != \"HTTPS\" || strings.TrimSpace(u.Scheme) == \"http\"\n}\n", 1},
		{"switch com ToLower", "package x\nfunc f(u U) {\n\tswitch strings.ToLower(u.Scheme) {\n\tcase \"https\":\n\t}\n}\n", 1},
		{"EqualFold com ToLower", "package x\nfunc f(u U) bool {\n\treturn strings.EqualFold(strings.ToLower(u.Scheme), \"https\")\n}\n", 1},
		{"esquema em variável (:=)", "package x\nfunc f(u U) bool {\n\tesq := u.Scheme\n\treturn esq != \"https\"\n}\n", 1},
		{"esquema em variável (=)", "package x\nfunc f(u U) bool {\n\tvar esq string\n\tesq = strings.ToLower(u.Scheme)\n\treturn esq == \"http\"\n}\n", 1},
		{"esquema em variável (var e múltipla)", "package x\nfunc f(u U) bool {\n\tvar a = u.Scheme\n\tb, host := u.Scheme, u.Host\n\t_ = host\n\treturn a == \"http\" || b == \"https\"\n}\n", 2},
		{"esquema em variável (switch e EqualFold)", "package x\nfunc f(u U) bool {\n\tesq := u.Scheme\n\tswitch esq {\n\tcase \"https\":\n\t}\n\treturn strings.EqualFold(esq, \"http\")\n}\n", 2},
		{"esquema em variável de função anônima", "package x\nfunc f(u U) func() bool {\n\treturn func() bool {\n\t\tesq := u.Scheme\n\t\treturn esq == \"https\"\n\t}\n}\n", 1},
		{"esquema em variável de função anônima de pacote", "package x\nvar f = func(u U) bool {\n\tesq := u.Scheme\n\treturn esq == \"https\"\n}\n", 1},
		{"esquema em variável de função anônima de pacote (ToLower)", "package x\nvar f = func(u U) bool {\n\tesq := strings.ToLower(u.Scheme)\n\treturn esq == \"https\"\n}\n", 1},
		{"variável de outra função anônima de pacote não vale", "package x\nvar f = func(u U) string {\n\tesq := u.Scheme\n\treturn esq\n}\nvar g = func(esq string) bool {\n\treturn esq == \"https\"\n}\n", 0},
		{"variável de outra função não vale", "package x\nfunc f(u U) string {\n\tesq := u.Scheme\n\treturn esq\n}\nfunc g(esq string) bool {\n\treturn esq == \"https\"\n}\n", 0},
		{"variável que não é esquema", "package x\nfunc f(u U) bool {\n\tesq := u.Host\n\treturn esq == \"https\"\n}\n", 0},
		{"atribuir o literal à variável", "package x\nfunc f(u U) string {\n\tesq := u.Scheme\n\tesq = \"https\"\n\treturn esq + \"://\"\n}\n", 0},
		{"ToLower sem esquema", "package x\nfunc f(s string) bool {\n\treturn strings.ToLower(s) == \"https\"\n}\n", 0},
		{"HasPrefix https://", "package x\nfunc f(x string) bool {\n\treturn strings.HasPrefix(x, \"https://\")\n}\n", 1},
		{"HasPrefix http://", "package x\nfunc f(x string) bool {\n\treturn !strings.HasPrefix(x, \"http://\")\n}\n", 1},
		{"HasPrefix http com ToLower", "package x\nfunc f(x string) bool {\n\treturn strings.HasPrefix(strings.ToLower(x), \"http\")\n}\n", 1},
		{"HasPrefix http (campo de configuração)", "package x\nfunc f(c C) bool {\n\treturn strings.HasPrefix(c.cfg.URL, \"http\")\n}\n", 1},
		{"HasPrefix de caminho", "package x\nfunc f(caminho string) bool {\n\treturn strings.HasPrefix(caminho, \"/https/\") || strings.HasPrefix(caminho, \"/v1/\") || strings.HasPrefix(caminho, \"httpd\")\n}\n", 0},
		{"HasPrefix sobre literal", "package x\nvar b = strings.HasPrefix(\"https://a.com\", \"https\")\n", 0},
		{"HasPrefix liberado", "package x\nfunc f(x string) bool {\n\t//url:ok modo simulado aceita http local\n\treturn strings.HasPrefix(x, \"http\")\n}\n", 0},
		{"var de pacote com HasPrefix", "package x\nvar ok = strings.HasPrefix(endereco, \"https://\")\n", 1},
		{"liberado (linha de cima)", "package x\nfunc f(u U) bool {\n\t//url:ok redirecionamento: só rebaixa de https\n\treturn u.Scheme == \"https\"\n}\n", 0},
		{"liberado (mesma linha)", "package x\nfunc f(u U) bool {\n\treturn u.Scheme == \"https\" //url:ok redirecionamento\n}\n", 0},
		{"liberado sem motivo reprova", "package x\nfunc f(u U) bool {\n\t//url:ok\n\treturn u.Scheme == \"https\"\n}\n", 2},
	}
	for _, c := range casos {
		if got := urlNaMao(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestNinguemValidaURLNaMao percorre api/internal (menos testes e a própria platform/rede, dona da conferência) e reprova quem
// confere o esquema de um endereço à mão (DUP-232). Sem teto: os 12 pontos de hoje viraram rede.ValidarURL e o número só pode
// ficar em zero. Também fica de fora o que for dublê de teste (`*fake*`), que imita o serviço externo, não valida endereço do produto.
func TestNinguemValidaURLNaMao(t *testing.T) {
	for _, f := range Fontes(t, "../..", Opcoes{Comentarios: true, PularPrefixos: []string{"platform/rede/"}}) {
		if strings.Contains(f.Rel, "fake") {
			continue
		}
		for _, m := range urlNaMao(f) {
			t.Error(m)
		}
	}
}
