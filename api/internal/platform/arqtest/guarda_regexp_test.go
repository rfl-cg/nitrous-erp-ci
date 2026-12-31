package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
)

// TestNinguemCompilaRegexDentroDeFuncao reprova `regexp.MustCompile`/`regexp.Compile` (e as variantes POSIX) com padrão
// constante dentro do corpo de uma função, inclusive em `func` literal dentro dela (PERF-11): o regex seria compilado a cada
// chamada. Padrão fixo vai para uma `var` de pacote, como no resto do código. Fica de fora a função `init`, que roda uma vez só.
// A exceção, se um dia precisar, entra em regexDentroDeFuncao com a contagem exata e o motivo.
//
// Limites (o que a guarda NÃO pega; TestGuardaDoRegexDeixaPassarOsLimites prova cada um):
//   - constante declarada em outro arquivo do mesmo pacote: `ast.Ident.Obj` só resolve dentro do próprio arquivo;
//   - constante de outro pacote (`outro.Padrao`): o padrão é um seletor, não um literal nem uma constante do arquivo;
//   - padrão montado com `fmt.Sprintf`, com uma variável ou com a chamada de uma função;
//   - `func` literal numa `var` de nível de pacote: a guarda só olha o corpo das `FuncDecl`;
//   - alias do compilador, `c := regexp.MustCompile; c("x")`: a chamada é por identificador, não por `regexp.X`;
//   - compilação por função de outro pacote que embrulha o `regexp` (a guarda vê só `regexp.X` no próprio pacote).
func TestNinguemCompilaRegexDentroDeFuncao(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range Fontes(t, raiz, Opcoes{}) {
		for _, a := range achadosRegexEmFuncao(f) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], a)
		}
	}
	for _, rel := range ConfereExcecoes(t, achou, regexDentroDeFuncao) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

// regexDentroDeFuncao lista, com a contagem exata, os arquivos liberados da guarda (nenhum hoje).
var regexDentroDeFuncao = map[string]Excecao{}

// compiladoresRegex são as funções do pacote regexp que compilam um padrão.
var compiladoresRegex = map[string]bool{"MustCompile": true, "Compile": true, "MustCompilePOSIX": true, "CompilePOSIX": true}

// achadosRegexEmFuncao devolve «arquivo:linha: msg» para cada compilação de padrão constante dentro de função (menos init).
func achadosRegexEmFuncao(f Fonte) []string {
	nome := NomeDoImport(f.Arquivo, "regexp")
	if nome == "" {
		return nil
	}
	var out []string
	for _, d := range f.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil || (fn.Recv == nil && fn.Name.Name == "init") {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) != 1 {
				return true
			}
			s, ok := c.Fun.(*ast.SelectorExpr)
			if !ok || !compiladoresRegex[s.Sel.Name] {
				return true
			}
			if p, ok := s.X.(*ast.Ident); !ok || p.Name != nome || !padraoConstante(c.Args[0]) {
				return true
			}
			out = append(out, Achado(f, c.Pos(), "regexp."+s.Sel.Name+" com padrão fixo dentro de "+fn.Name.Name+
				" compila o regex a cada chamada: guarde-o numa var de pacote (PERF-11)"))
			return true
		})
	}
	return out
}

// padraoConstante diz se e é um texto fixo: literal, constante declarada no arquivo, ou soma/parênteses só deles.
func padraoConstante(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.BasicLit:
		return v.Kind == token.STRING
	case *ast.ParenExpr:
		return padraoConstante(v.X)
	case *ast.BinaryExpr:
		return v.Op == token.ADD && padraoConstante(v.X) && padraoConstante(v.Y)
	case *ast.Ident:
		return v.Obj != nil && v.Obj.Kind == ast.Con
	}
	return false
}

// TestGuardaDoRegexPegaCasos prova que a guarda funciona: o padrão fixo compilado dentro de função (ou de func literal nela)
// é reprovado; em var de pacote, montado em tempo de execução ou em init passa.
func TestGuardaDoRegexPegaCasos(t *testing.T) {
	casos := []struct {
		nome, src string
		quer      int
	}{
		{"MustCompile literal em função", "package p\nimport \"regexp\"\nfunc f(s string) bool {\n\treturn regexp.MustCompile(\"x\").MatchString(s)\n}\n", 1},
		{"Compile literal em método", "package p\nimport \"regexp\"\ntype T struct{}\nfunc (T) f() {\n\tre, _ := regexp.Compile(`^\\d+$`)\n\t_ = re\n}\n", 1},
		{"func literal dentro de função", "package p\nimport \"regexp\"\nfunc f() func(string) bool {\n\treturn func(s string) bool { return regexp.MustCompile(\"x\").MatchString(s) }\n}\n", 1},
		{"padrão somado de literais", "package p\nimport \"regexp\"\nfunc f(s string) bool {\n\treturn regexp.MustCompile(\"a\" + `b`).MatchString(s)\n}\n", 1},
		{"constante do arquivo", "package p\nimport \"regexp\"\nconst pad = \"x\"\nfunc f(s string) bool {\n\treturn regexp.MustCompile(pad).MatchString(s)\n}\n", 1},
		{"import com outro nome", "package p\nimport rx \"regexp\"\nfunc f(s string) bool {\n\treturn rx.MustCompilePOSIX(\"x\").MatchString(s)\n}\n", 1},
		{"var de pacote passa", "package p\nimport \"regexp\"\nvar reX = regexp.MustCompile(\"x\")\nfunc f(s string) bool {\n\treturn reX.MatchString(s)\n}\n", 0},
		{"tabela de pacote passa", "package p\nimport \"regexp\"\nvar t = []*regexp.Regexp{regexp.MustCompile(\"x\")}\n", 0},
		{"fábrica em var de pacote passa", "package p\nimport \"regexp\"\nvar tag = func(n string) *regexp.Regexp { return regexp.MustCompile(`<` + n + `>`) }\n", 0},
		{"padrão montado em execução passa", "package p\nimport \"regexp\"\nfunc f(v, s string) bool {\n\treturn regexp.MustCompile(`(^|\\W)` + regexp.QuoteMeta(v)).MatchString(s)\n}\n", 0},
		{"init passa", "package p\nimport \"regexp\"\nvar reX *regexp.Regexp\nfunc init() {\n\treX = regexp.MustCompile(\"x\")\n}\n", 0},
		{"outro pacote com o mesmo método passa", "package p\nfunc f() {\n\tregexp.MustCompile(\"x\")\n}\n", 0},
	}
	for _, c := range casos {
		achados := achadosRegexEmFuncao(Plantada(t, "x.go", c.src))
		if len(achados) != c.quer {
			t.Errorf("%s: achados = %d, queria %d (%v)", c.nome, len(achados), c.quer, achados)
		}
	}
}

// TestGuardaDoRegexDeixaPassarOsLimites documenta, com casos executáveis, o que a guarda não cobre (ver os limites no comentário
// de TestNinguemCompilaRegexDentroDeFuncao). Não é promessa de cobertura: se um caso passar a dar achado, a guarda melhorou e
// o comentário e este teste mudam juntos.
func TestGuardaDoRegexDeixaPassarOsLimites(t *testing.T) {
	casos := []struct {
		nome   string
		fontes []string // a primeira é o arquivo que declara; as demais são lidas em seguida (pacote com vários arquivos)
	}{
		{"constante de outro arquivo do pacote", []string{
			"package p\nconst pad = \"x\"\n",
			"package p\nimport \"regexp\"\nfunc f(s string) bool {\n\treturn regexp.MustCompile(pad).MatchString(s)\n}\n",
		}},
		{"constante de outro pacote", []string{
			"package p\nimport (\n\t\"regexp\"\n\t\"x/outro\"\n)\nfunc f(s string) bool {\n\treturn regexp.MustCompile(outro.Padrao).MatchString(s)\n}\n",
		}},
		{"padrão montado com fmt.Sprintf", []string{
			"package p\nimport (\n\t\"fmt\"\n\t\"regexp\"\n)\nfunc f(s string) bool {\n\treturn regexp.MustCompile(fmt.Sprintf(`^%s$`, \"x\")).MatchString(s)\n}\n",
		}},
		{"padrão vindo de parâmetro", []string{
			"package p\nimport \"regexp\"\nfunc f(pad, s string) bool {\n\treturn regexp.MustCompile(pad).MatchString(s)\n}\n",
		}},
		{"func literal numa var de pacote", []string{
			"package p\nimport \"regexp\"\nvar f = func(s string) bool { return regexp.MustCompile(\"x\").MatchString(s) }\n",
		}},
		{"alias de método do regexp", []string{
			"package p\nimport \"regexp\"\nfunc f(s string) bool {\n\tc := regexp.MustCompile\n\treturn c(\"x\").MatchString(s)\n}\n",
		}},
		{"embrulho em outro pacote", []string{
			"package p\nimport \"x/util\"\nfunc f(s string) bool {\n\treturn util.Compila(\"x\").MatchString(s)\n}\n",
		}},
	}
	for _, c := range casos {
		var f Fonte
		for i, src := range c.fontes {
			fo := Plantada(t, "arq"+strconv.Itoa(i)+".go", src)
			if i == len(c.fontes)-1 {
				f = fo
			}
		}
		if achados := achadosRegexEmFuncao(f); len(achados) != 0 {
			t.Errorf("%s: a guarda deveria deixar passar (limite documentado), achou %v", c.nome, achados)
		}
	}
}

// TestGuardaRegexComApelido: a guarda acha o regexp com o apelido que o arquivo der, e `import _` não tem nome local para achar.
func TestGuardaRegexComApelido(t *testing.T) {
	rx := Plantada(t, "x.go", "package p\nimport rx \"regexp\"\nfunc f() { rx.MustCompile(\"x\") }\n")
	if n := len(achadosRegexEmFuncao(rx)); n != 1 {
		t.Errorf("apelido rx: achados = %d, queria 1", n)
	}
	pt := Plantada(t, "y.go", "package p\nimport _ \"regexp\"\nfunc f() { regexp.MustCompile(\"x\") }\n")
	if n := len(achadosRegexEmFuncao(pt)); n != 0 {
		t.Errorf("import _: achados = %d, queria 0", n)
	}
}
