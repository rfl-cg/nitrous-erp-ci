package apperr

import (
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// chamaError diz se e é `x.Error()` (a mensagem do erro).
func chamaError(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 0 {
		return false
	}
	s, ok := c.Fun.(*ast.SelectorExpr)
	return ok && s.Sel.Name == "Error"
}

// mensagemDe diz se e é o texto de um erro: `x.Error()`, esse texto em `strings.ToLower/ToUpper/TrimSpace(...)` (em qualquer fundura: trocar a
// caixa ou aparar o texto não o torna outra coisa) ou uma variável da função que guardou um desses (`m := err.Error()`), em `vars`.
func mensagemDe(e ast.Expr, vars map[string]bool) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return mensagemDe(x.X, vars)
	case *ast.Ident:
		return vars[x.Name]
	case *ast.CallExpr:
		if chamaError(x) || erroFormatado(x) {
			return true
		}
		if s, ok := x.Fun.(*ast.SelectorExpr); ok && len(x.Args) == 1 {
			if pkg, _ := s.X.(*ast.Ident); pkg != nil && pkg.Name == "strings" {
				switch s.Sel.Name {
				case "ToLower", "ToUpper", "TrimSpace":
					return mensagemDe(x.Args[0], vars)
				}
			}
		}
	}
	return false
}

// erroFormatado reconhece as formas diretas de converter err em texto sem
// confundir fmt.Sprint de identificadores comuns com uma mensagem de erro.
func erroFormatado(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "fmt" {
		return false
	}
	switch sel.Sel.Name {
	case "Sprint":
		if len(c.Args) != 1 {
			return false
		}
	case "Sprintf":
		if len(c.Args) != 2 {
			return false
		}
		formato, ok := c.Args[0].(*ast.BasicLit)
		if !ok || formato.Value != `"%v"` {
			return false
		}
	default:
		return false
	}
	id, ok := c.Args[len(c.Args)-1].(*ast.Ident)
	return ok && id.Name == "err"
}

// decisoesPeloTexto devolve a posição de cada decisão tomada pelo texto de um erro (ROB-54, ampliada no ROB-55): `strings.Contains/
// HasPrefix/HasSuffix/Index/EqualFold(x.Error(), …)` e `x.Error() ==/!= …` (menos a comparação com nil, que é outro `Error()`), com o
// texto em `strings.ToLower/ToUpper/TrimSpace(...)` ou guardado antes numa variável da mesma função (`m := err.Error()` e depois
// `strings.Contains(m, …)`). Trocar a frase de um erro não pode mudar o que o sistema faz: a decisão sai do tipo (`errors.Is`/`errors.As`) ou do
// `apperr.Error.Code`. `//texto:ok motivo` na linha ou na de cima libera quem não tem tipo nem código (mensagem de biblioteca sem tipo exportado).
// Não pega: a variável que passa por outra função, por campo ou por atribuição em vários passos, nem formatos livres de fmt.Sprintf.
func decisoesPeloTexto(f arqtest.Fonte) []token.Pos {
	var out []token.Pos
	var escopo func(corpo *ast.BlockStmt, herdadas map[string]bool)
	escopo = func(corpo *ast.BlockStmt, herdadas map[string]bool) {
		vars := make(map[string]bool, len(herdadas))
		for k, v := range herdadas {
			vars[k] = v
		}
		// A atribuição só vale depois de avaliar o lado direito.
		locais := map[string]bool{}
		var pilha []ast.Node
		ast.Inspect(corpo, func(n ast.Node) bool {
			if n == nil {
				ultimo := pilha[len(pilha)-1]
				pilha = pilha[:len(pilha)-1]
				switch x := ultimo.(type) {
				case *ast.AssignStmt:
					if len(x.Lhs) == len(x.Rhs) {
						valores := make([]bool, len(x.Rhs))
						for i, r := range x.Rhs {
							valores[i] = mensagemDe(r, vars)
						}
						for i, l := range x.Lhs {
							if id, ok := l.(*ast.Ident); ok {
								if x.Tok == token.DEFINE {
									locais[id.Name] = true
								}
								vars[id.Name] = valores[i]
							}
						}
					}
				case *ast.ValueSpec:
					for i, id := range x.Names {
						locais[id.Name] = true
						vars[id.Name] = len(x.Names) == len(x.Values) && mensagemDe(x.Values[i], vars)
					}
				}
				return true
			}
			if b, ok := n.(*ast.BlockStmt); ok && b != corpo {
				escopo(b, vars)
				return false
			}
			if lit, ok := n.(*ast.FuncLit); ok {
				escopo(lit.Body, vars)
				return false
			}
			pilha = append(pilha, n)
			switch x := n.(type) {
			case *ast.CallExpr:
				s, ok := x.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if pkg, _ := s.X.(*ast.Ident); pkg != nil && pkg.Name == "strings" && len(x.Args) > 0 && mensagemDe(x.Args[0], vars) {
					switch s.Sel.Name {
					case "Contains", "ContainsAny", "HasPrefix", "HasSuffix", "Index", "EqualFold":
						out = append(out, x.Pos())
					}
				}
			case *ast.BinaryExpr:
				if (x.Op == token.EQL || x.Op == token.NEQ) && (mensagemDe(x.X, vars) || mensagemDe(x.Y, vars)) {
					if id, ok := x.Y.(*ast.Ident); !ok || id.Name != "nil" {
						out = append(out, x.Pos())
					}
				}
			}
			return true
		})
		// Um ramo pode não executar. Só propaga texto de erro, sem apagar o valor do outro caminho.
		for nome, texto := range vars {
			if texto && !locais[nome] && herdadas != nil {
				herdadas[nome] = true
			}
		}
	}
	for _, d := range f.Arquivo.Decls {
		ast.Inspect(d, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				if x.Body != nil {
					escopo(x.Body, nil)
				}
				return false
			case *ast.FuncLit: // função literal fora de função (var x = func…)
				escopo(x.Body, nil)
				return false
			}
			return true
		})
	}
	return out
}

func TestDecisoesPeloTextoReconhece(t *testing.T) {
	f := arqtest.Plantada(t, "x.go", `package x

import "strings"

func a(err error) bool { return strings.Contains(err.Error(), "limite") }
func b(err error) bool { return err.Error() == "x" }
func c(err error) bool { return strings.HasPrefix(e.Err.Error(), "x") }
func d(err error) bool { return "x" != err.Error() }
func e(err error) bool { return strings.Contains(err.Error(), "tls:") } //texto:ok sem tipo exportado
func g(p *P) bool      { return p.Error() != nil }
func h(err error) bool { return strings.Contains(strings.ToLower(err.Error()), "x") && errors.Is(err, io.EOF) }
func i(err error) bool { return strings.Contains(s, "x") && s == err.Error()[:1] }
func j(err error) bool { return strings.HasSuffix(strings.TrimSpace(err.Error()), "x") }
func k(err error) bool { return strings.ToUpper(strings.TrimSpace(err.Error())) == "X" }
func l(err error) bool { return strings.EqualFold(strings.ToLower(err.Error()), "x") }
func m(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "x")
}
func n(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Index(msg, "x") >= 0
}
func o(err error) bool {
	var msg = err.Error()
	return msg == "x"
}
func p(err error) bool {
	var msg string
	msg = strings.TrimSpace(err.Error())
	return strings.HasPrefix(msg, "x")
}
func q(err error) func() bool {
	msg := err.Error()
	return func() bool { return strings.Contains(msg, "x") }
}
func r(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "x") //texto:ok sem tipo exportado
}
func u(err error) string {
	msg := err.Error()
	log(msg)
	return "falhou: " + msg
}
func v(err error, s string) bool {
	msg := err.Error()
	msg = "outra"
	return strings.Contains(s, "x") && strings.Contains(strings.ToLower(s), "x") && strings.TrimSpace(s) == "x"
}
func w(err error) bool {
	f := func() bool { return strings.Contains(err.Error(), "x") }
	return f()
}
func y(err error) bool {
	msg := err.Error()
	return strings.Contains(strings.ToLower(other), "x") || strings.ToLower(msg) == "x"
}
func z1(err error) bool {
	x := func(msg string) bool { return strings.Contains(msg, "x") }
	return x("a")
}
`)
	var linhas []int
	for _, p := range decisoesPeloTexto(f) {
		if !arqtest.Liberada(f, p, "//texto:ok ") {
			linhas = append(linhas, f.Fset.Position(p).Line)
		}
	}
	// Reprovam: a (5), b (6), c (7), d (8); as embrulhadas h (11), j (13), k (14), l (15); as de uma variável m (18), n (22), o (26), p (31), q (35),
	// w (52, dentro de função literal), y (57: a comparação `strings.ToLower(msg) == "x"`; o `strings.ToLower(other)` da mesma linha não conta). Não reprovam: e e r têm motivo; g compara com nil; i corta o texto do erro;
	// u só usa a variável como mensagem; v reatribui outro texto e só lê `s`; z1 chama `Contains` num parâmetro de texto que não vem de um erro.
	quer := []int{5, 6, 7, 8, 11, 13, 14, 15, 18, 22, 26, 31, 35, 52, 57}
	if fmt.Sprint(linhas) != fmt.Sprint(quer) {
		t.Fatalf("linhas = %v, esperava %v", linhas, quer)
	}
	// marcador sem motivo não libera
	sem := arqtest.Plantada(t, "y.go", "package y\nfunc a(err error) bool { return err.Error() == \"x\" } //texto:ok\n")
	if p := decisoesPeloTexto(sem); len(p) != 1 || arqtest.Liberada(sem, p[0], "//texto:ok ") {
		t.Fatalf("o marcador sem motivo não pode liberar: %v", p)
	}
}

// TestArquiteturaNinguemDecidePeloTextoDoErro: nenhum código de produção (fora dos testes e dos pacotes `contrato`, que conferem
// que o erro não vaza segredo) decide por `strings.Contains(err.Error(), …)` ou `err.Error() == …`.
func TestArquiteturaNinguemDecidePeloTextoDoErro(t *testing.T) {
	raiz := filepath.Join("..", "..")
	var achados []string
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Comentarios: true}) {
		if strings.Contains(f.Rel, "contrato") {
			continue
		}
		for _, p := range decisoesPeloTexto(f) {
			if !arqtest.Liberada(f, p, "//texto:ok ") {
				achados = append(achados, arqtest.Achado(f, p, "decide pelo texto do erro; use errors.Is/errors.As ou apperr.Error.Code (ou `//texto:ok motivo`)"))
			}
		}
		for _, p := range arqtest.SemMotivo(f.Fset, f.Arquivo, "//texto:ok") {
			achados = append(achados, arqtest.Achado(f, p, "`//texto:ok` sem motivo"))
		}
	}
	if len(achados) > 0 {
		t.Fatalf("%d decisões pelo texto do erro:\n%s", len(achados), strings.Join(achados, "\n"))
	}
}

// caminhoApperr é o caminho de import deste pacote, como os outros o importam.
const caminhoApperr = "nitrous/api/internal/platform/apperr"

// literaisDeErroMontadosNaMao devolve a posição de cada `&apperr.Error{…}` com `Code` e só os campos `Kind`, `Code`, `Msg` e `Retry` (DUP-160):
// é o que `ConflictCode`, `ForbiddenCode`, `UnauthorizedCode` e `TooManyRequestsCode` já fazem. Montar o literal na mão obriga a lembrar de
// cada campo novo do `Error` (como a `Causa` do ROB-40) em cada ponto. Fica de fora quem leva `Fields`, `Causa` ou outro campo, e o que
// não leva `Code` (o `apperr.Conflict` e companhia cobrem esse). `//apperr:ok motivo` libera o que precisa do literal.
// Não pega: o literal sem o prefixo do pacote (só dentro de `platform/apperr`, que fica de fora), nem o criado por `new(apperr.Error)`.
func literaisDeErroMontadosNaMao(f arqtest.Fonte) []token.Pos {
	nome := arqtest.NomeDoImport(f.Arquivo, caminhoApperr)
	if nome == "" {
		return nil
	}
	var out []token.Pos
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		s, ok := c.Type.(*ast.SelectorExpr)
		if !ok || s.Sel.Name != "Error" {
			return true
		}
		if pkg, _ := s.X.(*ast.Ident); pkg == nil || pkg.Name != nome {
			return true
		}
		temCode := false
		for _, e := range c.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok {
				return true // literal posicional: não é o padrão que a guarda procura
			}
			k, _ := kv.Key.(*ast.Ident)
			if k == nil {
				return true
			}
			switch k.Name {
			case "Code":
				temCode = true
			case "Kind", "Msg", "Retry":
			default:
				return true // Fields, Causa...: o construtor não cobre
			}
		}
		if temCode {
			out = append(out, c.Pos())
		}
		return true
	})
	return out
}

func TestLiteraisDeErroMontadosNaMaoReconhece(t *testing.T) {
	f := arqtest.Plantada(t, "x.go", `package x

import "nitrous/api/internal/platform/apperr"

var a = &apperr.Error{Kind: apperr.KindConflict, Code: "c", Msg: "m"}
var b = &apperr.Error{Code: "c", Kind: apperr.KindTooManyRequests, Msg: "m", Retry: 1}
var c = &apperr.Error{Kind: apperr.KindInvalid, Code: "c", Msg: "m", Fields: nil}
var d = &apperr.Error{Kind: apperr.KindConflict, Msg: "m"}
var e = &apperr.Error{Kind: apperr.KindConflict, Code: "c", Msg: "m", Causa: nil}
var g = &apperr.Error{Kind: apperr.KindConflict, Code: "c", Msg: "m"} //apperr:ok precisa do literal
var i = &other.Error{Kind: 1, Code: "c", Msg: "m"}
var j = ConflictCode("c", "m")
var k = &apperr.Error{
	Kind: apperr.KindConflict,
	Code: "c",
	Msg:  "m",
}
`)
	var linhas []int
	for _, p := range literaisDeErroMontadosNaMao(f) {
		if !arqtest.Liberada(f, p, "//apperr:ok ") {
			linhas = append(linhas, f.Fset.Position(p).Line)
		}
	}
	// Reprovam: a (5), b (6, com o Code primeiro e o Retry), k (13, em várias linhas). Não reprovam: c e e levam Fields e Causa; d não tem
	// Code; g tem motivo; i é de outro pacote; j é o construtor.
	quer := []int{5, 6, 13}
	if fmt.Sprint(linhas) != fmt.Sprint(quer) {
		t.Fatalf("linhas = %v, esperava %v", linhas, quer)
	}
	// o apelido do import vale
	al := arqtest.Plantada(t, "z.go", "package z\nimport ae \"nitrous/api/internal/platform/apperr\"\nvar a = &ae.Error{Kind: ae.KindForbidden, Code: \"c\", Msg: \"m\"}\n")
	if p := literaisDeErroMontadosNaMao(al); len(p) != 1 {
		t.Fatalf("o apelido do import não foi reconhecido: %v", p)
	}
	sem := arqtest.Plantada(t, "y.go", "package y\nimport \"nitrous/api/internal/platform/apperr\"\nvar a = &apperr.Error{Kind: apperr.KindConflict, Code: \"c\", Msg: \"m\"} //apperr:ok\n")
	if p := literaisDeErroMontadosNaMao(sem); len(p) != 1 || arqtest.Liberada(sem, p[0], "//apperr:ok ") {
		t.Fatalf("o marcador sem motivo não pode liberar: %v", p)
	}
}

// literaisNaMao são os arquivos liberados da guarda, com a contagem exata e o motivo (só desce; nenhum hoje).
var literaisNaMao = map[string]arqtest.Excecao{}

// TestArquiteturaErroComCodigoUsaConstrutor: fora de `platform/apperr`, nenhum código de produção monta `&apperr.Error{Kind, Code, Msg}` na
// mão; usa `ConflictCode`, `ForbiddenCode`, `UnauthorizedCode` ou `TooManyRequestsCode` (DUP-160).
func TestArquiteturaErroComCodigoUsaConstrutor(t *testing.T) {
	raiz := filepath.Join("..", "..")
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Comentarios: true, PularPrefixos: []string{"platform/apperr/"}}) {
		for _, p := range literaisDeErroMontadosNaMao(f) {
			if !arqtest.Liberada(f, p, "//apperr:ok ") {
				achou[f.Rel]++
				msgs[f.Rel] = append(msgs[f.Rel], arqtest.Achado(f, p, "literal &apperr.Error{Kind, Code, Msg} montado na mão; use apperr.ConflictCode/ForbiddenCode/UnauthorizedCode/TooManyRequestsCode (ou `//apperr:ok motivo`)"))
			}
		}
		for _, p := range arqtest.SemMotivo(f.Fset, f.Arquivo, "//apperr:ok") {
			t.Error(arqtest.Achado(f, p, "`//apperr:ok` sem motivo"))
		}
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, literaisNaMao) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

func TestDecisaoDepoisDeReatribuir(t *testing.T) {
	f := arqtest.Plantada(t, "x.go", `package x
func f(err error, nome string) {
 msg:=fmt.Sprint(err)
 if msg=="a" {}
 if ok {msg="b"; if msg=="b"{}}
 if msg=="c" {}
 msg="d"
 if ok {if msg=="e" {}}
 if strings.Contains(fmt.Sprintf("%v", err),"x"){}
 if fmt.Sprint(nome)=="a" {}
 var aviso string
 if err != nil { aviso = err.Error() }
 if strings.Contains(aviso,"x") {}
 var outro string
 if ok { outro := err.Error(); _ = outro }
 if strings.Contains(outro,"x") {}
}`)
	var linhas []int
	for _, p := range decisoesPeloTexto(f) {
		linhas = append(linhas, f.Fset.Position(p).Line)
	}
	if fmt.Sprint(linhas) != "[4 6 9 13]" {
		t.Fatalf("decisões nas linhas %v", linhas)
	}
}
