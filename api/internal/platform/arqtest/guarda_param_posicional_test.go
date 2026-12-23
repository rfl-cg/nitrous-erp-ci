package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// marcadorPosicional libera, com motivo, um `$n` montado à mão que a guarda enxerga mas que é outra coisa (o SET de um UPDATE, por exemplo).
const marcadorPosicional = "//posicional:ok"

// formatoComPosicional casa o `$%d` e o `$%[n]d` de um formato do fmt.Sprintf.
var formatoComPosicional = regexp.MustCompile(`\$%(\[[0-9]+\])?d`)

// paramPosicionalAMao devolve «arquivo:linha: msg» para cada `$n` calculado à mão com o tamanho da lista de argumentos (DUP-199, DUP-200):
// o número do parâmetro vem de `len(args)` em vez de vir do argumento que acabou de entrar. Quem acrescenta um filtro no meio erra o número
// e a consulta devolve a linha errada sem erro; a forma única é db.Condicoes (`Param`, `Add`, `AddArgs`, `Proximo`). Formas:
//
//	(a) fmt.Sprintf("… $%d …", len(args))   (o formato traz `$%d` ou `$%[n]d` e algum argumento chama len)
//	(b) strconv.Itoa(len(X)), com ou sem ± k, em que X termina em args ou Args   ("$" + strconv.Itoa(len(args)))
//	(c) as mesmas duas formas com o tamanho guardado antes numa variável da mesma função (`n := len(args)` … `fmt.Sprintf("$%d", n)`,
//	    `strconv.Itoa(n+1)`), com ou sem ± k
//
// `//posicional:ok motivo` na linha ou na de cima libera (e o marcador sem motivo não vale; o marcador que não libera nada também é achado).
//
// Também vê (DUP-212): fmt.Sprint(len(args)) e strconv.FormatInt(int64(len(args)), 10) no lugar do Itoa; o formato escrito por concatenação de
// literais (`"a = " + "$%d"`), direto ou guardado numa variável ou constante da função ou do arquivo; e o tamanho que passa por mais de uma
// variável (`m := n`, `n2 := m + 1`), até a lista não crescer mais.
//
// Lacunas, de propósito: não enxerga o `$n` que chega de fora sem len (`func marcador(col, p string)`, `nComum+1`, um número passado como
// parâmetro), o formato que vem de outro arquivo ou pacote (`fmt.Sprintf(pkg.Formato, len(args))`), nem o `"$"+x` com x vindo de outro
// pacote ou de uma chamada. Esses são do mesmo bloco e saem junto quando a lista é convertida.
func paramPosicionalAMao(f Fonte) []string {
	var out []string
	usadas := map[int]bool{}         // linhas que um achado (liberado ou não) ocupa e a de cima: onde um marcador tem o que liberar
	doArquivo := map[string]string{} // const e var do nível do arquivo (os de dentro de função valem só nela)
	for _, d := range f.Arquivo.Decls {
		if g, ok := d.(*ast.GenDecl); ok {
			for k, v := range textosGuardados(g) {
				doArquivo[k] = v
			}
		}
	}
	for _, d := range f.Arquivo.Decls {
		vars := variaveisComTamanhoDeArgs(d)
		textos := textosGuardados(d)
		for k, v := range doArquivo {
			if _, ok := textos[k]; !ok {
				textos[k] = v
			}
		}
		ast.Inspect(d, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			var msg string
			switch {
			case ehSprintfComPosicional(c, vars, textos):
				msg = "`$n` montado com fmt.Sprintf e len(…): use db.Condicoes (Param, Add, AddArgs) (DUP-199)"
			case ehItoaDoTamanhoDeArgs(c, vars):
				msg = "`$n` montado com strconv.Itoa, fmt.Sprint ou strconv.FormatInt de len(args): use db.Condicoes (Param, Add, Proximo) (DUP-199)"
			default:
				return true
			}
			l := f.Fset.Position(c.Pos()).Line
			usadas[l], usadas[l-1] = true, true
			if !Liberada(f, c.Pos(), marcadorPosicional) {
				out = append(out, Achado(f, c.Pos(), msg+" ou escreva `"+marcadorPosicional+" motivo`"))
			}
			return true
		})
	}
	for _, p := range SemMotivo(f.Fset, f.Arquivo, marcadorPosicional) {
		out = append(out, Achado(f, p, "`"+marcadorPosicional+"` sem motivo"))
	}
	for l := range LinhasMarcadas(f.Fset, f.Arquivo, marcadorPosicional) {
		if !usadas[l] {
			out = append(out, Achado(f, f.Fset.File(f.Arquivo.Pos()).LineStart(l), "`"+marcadorPosicional+"` sem uso: a guarda não acha `$n` com len(args) nesta linha nem na de baixo; apague o marcador"))
		}
	}
	return out
}

// variaveisComTamanhoDeArgs devolve os nomes que recebem len(X) (X terminando em args ou Args, com ou sem ± k) dentro da declaração: o
// `n := len(args)` ou o `iLoja = len(b.Args)` cujo valor vai depois para um `$%d`. Os nomes que recebem outro desses (`m := n`,
// `n2 := m + 1`) também entram, até a lista não crescer mais (DUP-212). Vale só dentro da mesma função.
func variaveisComTamanhoDeArgs(d ast.Decl) map[string]bool {
	type atribuicao struct {
		nome string
		rhs  ast.Expr
	}
	var atribs []atribuicao
	ast.Inspect(d, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			return true
		}
		for i, l := range as.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name != "_" {
				atribs = append(atribs, atribuicao{id.Name, as.Rhs[i]})
			}
		}
		return true
	})
	vars := map[string]bool{}
	for cresceu := true; cresceu; {
		cresceu = false
		for _, a := range atribs {
			if !vars[a.nome] && comTamanhoDeArgs(a.rhs, vars) {
				vars[a.nome], cresceu = true, true
			}
		}
	}
	return vars
}

// comTamanhoDeArgs: a expressão é len(X) ou len(X) ± k (ou k + len(X)), com X terminando em args ou Args, ou uma das variáveis que já
// guardam esse tamanho (com ou sem ± k).
func comTamanhoDeArgs(e ast.Expr, vars map[string]bool) bool {
	e = ast.Unparen(e)
	if b, ok := e.(*ast.BinaryExpr); ok && (b.Op == token.ADD || b.Op == token.SUB) {
		return comTamanhoDeArgs(b.X, vars) || comTamanhoDeArgs(b.Y, vars)
	}
	if id, ok := e.(*ast.Ident); ok && vars[id.Name] {
		return true
	}
	return tamanhoDeArgs(e)
}

// textosGuardados devolve os textos que o nó guarda em nome próprio e que se resolvem só com literais e `+`: `f := "a = " + "$%d"`,
// `const f = "a = $%d"`, `var f = …`. Serve ao formato do Sprintf que não vem escrito no próprio Sprintf.
func textosGuardados(n ast.Node) map[string]string {
	out := map[string]string{}
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if len(x.Lhs) == len(x.Rhs) {
				for i, l := range x.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						if t, ok := textoLiteral(x.Rhs[i]); ok {
							out[id.Name] = t
						}
					}
				}
			}
		case *ast.ValueSpec:
			if len(x.Names) == len(x.Values) {
				for i, id := range x.Names {
					if t, ok := textoLiteral(x.Values[i]); ok {
						out[id.Name] = t
					}
				}
			}
		}
		return true
	})
	return out
}

// textoLiteral resolve um texto escrito só com literais e `+` (e parênteses): "a" + "b" vale "ab".
func textoLiteral(e ast.Expr) (string, bool) {
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		t, err := strconv.Unquote(x.Value)
		return t, err == nil
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		l, ok1 := textoLiteral(x.X)
		r, ok2 := textoLiteral(x.Y)
		return l + r, ok1 && ok2
	}
	return "", false
}

// usaVariavel diz se a expressão cita algum dos nomes.
func usaVariavel(e ast.Expr, vars map[string]bool) bool {
	if len(vars) == 0 {
		return false
	}
	achou := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && vars[id.Name] {
			achou = true
		}
		return !achou
	})
	return achou
}

// ehSprintfComPosicional: fmt.Sprintf cujo formato é um texto com `$%d`/`$%[n]d` (literal, literais concatenados ou um nome de textos) e que
// recebe algum argumento com len(…).
func ehSprintfComPosicional(c *ast.CallExpr, vars map[string]bool, textos map[string]string) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Sprintf" || len(c.Args) < 2 {
		return false
	}
	if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "fmt" {
		return false
	}
	formato, ok := textoLiteral(c.Args[0])
	if id, eNome := ast.Unparen(c.Args[0]).(*ast.Ident); eNome {
		formato, ok = textos[id.Name]
	}
	if !ok || !formatoComPosicional.MatchString(formato) {
		return false
	}
	for _, a := range c.Args[1:] {
		if temLen(a) || usaVariavel(a, vars) {
			return true
		}
	}
	return false
}

// temLen diz se a expressão chama o len embutido em algum ponto.
func temLen(e ast.Expr) bool {
	achou := false
	ast.Inspect(e, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "len" {
				achou = true
			}
		}
		return !achou
	})
	return achou
}

// ehItoaDoTamanhoDeArgs: o tamanho da lista de argumentos virando texto: strconv.Itoa(len(X)), fmt.Sprint(len(X)) ou
// strconv.FormatInt(int64(len(X)), 10), com ± k (ou k + len(X)), com X terminando em args ou Args, ou com uma variável que recebeu esse tamanho.
func ehItoaDoTamanhoDeArgs(c *ast.CallExpr, vars map[string]bool) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	var arg ast.Expr
	switch {
	case pkg.Name == "strconv" && sel.Sel.Name == "Itoa" && len(c.Args) == 1,
		pkg.Name == "fmt" && sel.Sel.Name == "Sprint" && len(c.Args) == 1:
		arg = c.Args[0]
	case pkg.Name == "strconv" && sel.Sel.Name == "FormatInt" && len(c.Args) == 2:
		arg = semConversao(c.Args[0])
	default:
		return false
	}
	return comTamanhoDeArgs(arg, vars) || usaVariavel(arg, vars)
}

// semConversao tira a conversão int64(x), int(x) (e os parênteses) de volta ao valor: int64(len(args)+1) vira len(args)+1.
func semConversao(e ast.Expr) ast.Expr {
	e = ast.Unparen(e)
	if c, ok := e.(*ast.CallExpr); ok && len(c.Args) == 1 {
		if id, ok := c.Fun.(*ast.Ident); ok && (id.Name == "int64" || id.Name == "int") {
			return semConversao(c.Args[0])
		}
	}
	return e
}

// tamanhoDeArgs: len(X) em que X é `args`, `Args` ou um seletor que termina assim (`c.args`, `b.Args`, `ps.Args`).
func tamanhoDeArgs(e ast.Expr) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(c.Args) != 1 {
		return false
	}
	if id, ok := c.Fun.(*ast.Ident); !ok || id.Name != "len" {
		return false
	}
	var nome string
	switch x := ast.Unparen(c.Args[0]).(type) {
	case *ast.Ident:
		nome = x.Name
	case *ast.SelectorExpr:
		nome = x.Sel.Name
	}
	return strings.HasSuffix(nome, "args") || strings.HasSuffix(nome, "Args")
}

// TestArquiteturaParamPosicionalSoEmDbCondicoes percorre api/internal (menos os testes e a própria platform/db): fora de platform/db o `$n`
// calculado com len(args) não existe mais (DUP-200 zerou o teto do DUP-199); o que sobra tem `//posicional:ok motivo`.
func TestArquiteturaParamPosicionalSoEmDbCondicoes(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range Fontes(t, raiz, Opcoes{PularPrefixos: []string{"platform/db/"}, Comentarios: true}) {
		for _, m := range paramPosicionalAMao(f) {
			t.Error(m)
		}
	}
}

func TestGuardaParamPosicionalReconheceOsCasosPlantados(t *testing.T) {
	casos := []struct {
		nome, corpo string
		achados     int
	}{
		{"forma (a): Sprintf com $%d e len", `w += fmt.Sprintf(" AND l.loja_id = $%d", len(args))`, 1},
		{"forma (a): $%[1]d", `w += fmt.Sprintf("a = $%[1]d OR b = $%[1]d", len(c.Args))`, 1},
		{"forma (a): len com ± k", `w += fmt.Sprintf("(ts, id) > ($%d, $%d)", len(args)-1, len(args))`, 1},
		{"forma (a): marcador de função", `arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }`, 1},
		{"forma (b): Itoa(len(args))", `w += " AND x = $" + strconv.Itoa(len(args))`, 1},
		{"forma (b): len(c.args) e len(b.Args)", `a := "$" + strconv.Itoa(len(c.args)) + "$" + strconv.Itoa(len(b.Args))`, 2},
		{"forma (b): com + k", `pos := strconv.Itoa(len(args) + 1)`, 1},
		{"forma (b): com - k e k + len", `a, b := strconv.Itoa(len(args)-2), strconv.Itoa(2+len(args))`, 2},
		{"forma (b): entre parênteses", `a := strconv.Itoa((len(args)))`, 1},
		{"n+1 sem len não é visto", `q := fmt.Sprintf("UPDATE t SET ordem = $%d WHERE id = $%d", n+1, n+2)`, 0},
		{"$%d sem len não é visto", `return fmt.Sprintf("$%d", n)`, 0},
		{"len sem $%d não é visto", `x := fmt.Sprintf("LIMIT %d", len(args))`, 0},
		{"Itoa de len de outra lista", `x := strconv.Itoa(len(linhas))`, 0},
		{"Itoa sem len", `x := strconv.Itoa(n + 1)`, 0},
		{"outro pacote Sprintf", `x := log.Sprintf("$%d", len(args))`, 0},
		{"formato que não é texto literal", `x := fmt.Sprintf(fmtPosicional, len(args))`, 0},
		{"comentário não conta", "// fmt.Sprintf(\"$%d\", len(args)) e strconv.Itoa(len(args))\n_ = 1", 0},
		{"texto entre aspas não conta", "s := `fmt.Sprintf(\"$%d\", len(args)) strconv.Itoa(len(args))`", 0},
		{"liberado com motivo (mesma linha)", `w += fmt.Sprintf("col = $%d", len(args)) //posicional:ok o SET de um UPDATE`, 0},
		{"liberado com motivo (linha de cima)", "//posicional:ok o SET de um UPDATE\nw += fmt.Sprintf(\"col = $%d\", len(args))", 0},
		{"marcador sem motivo não vale (e é achado)", "//posicional:ok\nw += fmt.Sprintf(\"col = $%d\", len(args))", 2},
		{"marcador sem uso é achado", "//posicional:ok motivo que não libera nada\n_ = 1", 1},
		{"marcador sem uso: o achado está duas linhas abaixo", "//posicional:ok motivo\n_ = 1\nw += fmt.Sprintf(\"col = $%d\", len(args))", 2},
		{"forma (c): n := len(args) e Sprintf", "n := len(args)\nw += fmt.Sprintf(\"a = $%d\", n)", 1},
		{"forma (c): atribuição com = e len(b.Args)", "var n int\nn = len(b.Args)\nw += fmt.Sprintf(\"a = $%d OR b = $%d\", n-1, n)", 1},
		{"forma (c): variável com ± k", "n := len(args) + 1\nw += fmt.Sprintf(\"a = $%d\", n)", 1},
		{"forma (c): Itoa da variável", "n := len(args)\nx := \"$\" + strconv.Itoa(n+1)", 1},
		{"forma (c): liberado com motivo", "n := len(args)\nw += fmt.Sprintf(\"a = $%d\", n) //posicional:ok o SET de um UPDATE", 0},
		{"forma (c): variável com o len de outra lista não vale", "n := len(linhas)\nw += fmt.Sprintf(\"a = $%d\", n)", 0},
		{"forma (c): a variável sem $%d não vale", "n := len(args)\nx := fmt.Sprintf(\"LIMIT %d\", n)", 0},
		{"forma (c): só o len guardado, sem Sprintf", "n := len(args)\n_ = n", 0},
		{"forma (b): fmt.Sprint(len(args))", `q := "WHERE p.id = $" + fmt.Sprint(len(args)) + "::uuid"`, 1},
		{"forma (b): fmt.Sprint(len(args)+1)", `q := "a = $" + fmt.Sprint(len(b.Args)+1)`, 1},
		{"forma (b): strconv.FormatInt(int64(len(args)), 10)", `q := "a = $" + strconv.FormatInt(int64(len(args)), 10)`, 1},
		{"forma (b): FormatInt com int64 e ± k", `q := "a = $" + strconv.FormatInt(int64(len(args)-1), 10)`, 1},
		{"forma (b): fmt.Sprint do len de outra lista é texto", `x := "e mais " + fmt.Sprint(len(d.Itens))`, 0},
		{"forma (b): fmt.Sprint sem len", `x := "n = " + fmt.Sprint(total)`, 0},
		{"forma (b): FormatInt do len de outra lista", `x := strconv.FormatInt(int64(len(linhas)), 10)`, 0},
		{"forma (b): Sprint do tamanho guardado", "n := len(args)\nx := \"$\" + fmt.Sprint(n)", 1},
		{"forma (b): Sprint liberado com motivo", `x := "$" + fmt.Sprint(len(args)) //posicional:ok o SET de um UPDATE`, 0},
		{"formato concatenado de literais", `w += fmt.Sprintf("a = " + "$%d", len(args))`, 1},
		{"formato concatenado em três pedaços e $%[n]d", `w += fmt.Sprintf("a = " + "$%" + "[1]d", len(args))`, 1},
		{"formato concatenado sem $%d não vale", `w += fmt.Sprintf("a = " + "%d", len(args))`, 0},
		{"formato em variável com literais concatenados", "f := \"a = \" + \"$%d\"\nw += fmt.Sprintf(f, len(args))", 1},
		{"formato em const da função", "const f = \"a = \" + \"$%d\"\nw += fmt.Sprintf(f, len(args))", 1},
		{"formato em var da função", "var f = \"a = $%d\"\nw += fmt.Sprintf(f, len(args))", 1},
		{"formato em variável sem $%d não vale", "f := \"LIMIT \" + \"%d\"\nw += fmt.Sprintf(f, len(args))", 0},
		{"formato em variável vinda de chamada não é visto", "f := formato()\nw += fmt.Sprintf(f, len(args))", 0},
		{"formato concatenado com variável não é visto", `w += fmt.Sprintf(prefixo + "$%d", len(args))`, 0},
		{"formato concatenado liberado com motivo", `w += fmt.Sprintf("col = " + "$%d", len(args)) //posicional:ok o SET de um UPDATE`, 0},
		{"argumento do Sprintf em duas linhas", "w += fmt.Sprintf(\"a = $%d\",\n\tlen(args))", 1},
		{"argumento do Sprintf em duas linhas, marcador na primeira", "w += fmt.Sprintf(\"a = $%d\", //posicional:ok o SET de um UPDATE\n\tlen(args))", 0},
		{"cadeia de 2 elos: m := n", "n := len(args)\nm := n\nw += fmt.Sprintf(\"a = $%d\", m)", 1},
		{"cadeia de 2 elos com + k", "n := len(args)\nn2 := n + 1\nw += fmt.Sprintf(\"a = $%d\", n2)", 1},
		{"cadeia de 3 elos", "n := len(args)\nm := n\no := m - 1\nx := \"$\" + strconv.Itoa(o)", 1},
		{"cadeia de 3 elos escrita fora de ordem", "var o, m int\no = m\nm = n\nn := len(args)\nw += fmt.Sprintf(\"a = $%d\", o)", 1},
		{"cadeia de 2 elos com = e len(b.Args)", "var n, m int\nm = n\nn = len(b.Args)\nx := strconv.Itoa(m)", 1},
		{"cadeia que não parte de len(args) não vale", "n := len(linhas)\nm := n\nw += fmt.Sprintf(\"a = $%d\", m)", 0},
		{"cadeia sem $%d não vale", "n := len(args)\nm := n\nx := fmt.Sprintf(\"LIMIT %d\", m)", 0},
		{"cadeia: variável de outro nome com valor solto não vale", "n := len(args)\nm := outro\nw += fmt.Sprintf(\"a = $%d\", m)", 0},
		{"lacuna de propósito: \"$\" + x com x de outro pacote", `w += "a = $" + pkg.Numero()`, 0},
		{"lacuna de propósito: formato de outro pacote", `w += fmt.Sprintf(pkg.Formato, len(args))`, 0},
	}
	for _, c := range casos {
		src := "package p\nfunc f() {\n" + c.corpo + "\n}\n"
		if got := paramPosicionalAMao(Plantada(t, "x.go", src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// O tamanho guardado numa variável vale só dentro da função onde foi guardado: o `n` de outra função não é o mesmo.
func TestGuardaParamPosicionalVariavelValeSoNaFuncao(t *testing.T) {
	src := "package p\nfunc a() {\nn := len(args)\n_ = n\n}\nfunc b(n int) string {\nreturn fmt.Sprintf(\"$%d\", n)\n}\n"
	if got := paramPosicionalAMao(Plantada(t, "x.go", src)); len(got) != 0 {
		t.Errorf("o n de outra função não vale: %v", got)
	}
}

// O formato guardado numa const ou var do arquivo vale nas funções dele; o guardado dentro de uma função vale só nela.
func TestGuardaParamPosicionalFormatoDoArquivo(t *testing.T) {
	src := "package p\nconst fmtPos = \"a = \" + \"$%d\"\nfunc a() string { return fmt.Sprintf(fmtPos, len(args)) }\n" +
		"func b() string { f := \"a = $%d\"; _ = f; return \"\" }\nfunc c() string { return fmt.Sprintf(f, len(args)) }\n"
	if got := paramPosicionalAMao(Plantada(t, "x.go", src)); len(got) != 1 {
		t.Errorf("só o a() usa o formato do arquivo, e o f de b() não vale em c(): %v", got)
	}
}
