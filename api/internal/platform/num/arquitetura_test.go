package num

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// TestArquitetura_NumeroDigitadoSoPorNum reprova `decimal.NewFromString(strings.Replace…(x, ",", "." …))` fora de
// platform/num (DUP-121): trocar vírgula por ponto à mão recusa «1.234,56» (vira «1.234.56»). Número digitado se lê por
// num.Dec (campo com erro) ou num.Texto (leitura solta), os dois com «1.234,56» → 1234.56.
//
// A guarda olha a troca dentro da própria chamada (atravessando strings.TrimSpace e os demais strings.Trim*) e, por função,
// a troca atribuída a uma variável («s = strings.ReplaceAll(…, ",", ".")») que depois entra em NewFromString (DUP-121c). A
// troca que antes tira os pontos de milhar («1.234,56» → «1234.56») é leitor próprio de formato fixo e fica de fora. O
// resultado de num.Normalizar que entra em NewFromString também é achado: Normalizar serve a quem valida com regex própria.
func TestArquitetura_NumeroDigitadoSoPorNum(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/num/"}})
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range fontes {
		for _, m := range append(achadosVirgulaAMao(f), achadosVirgulaEmVariavel(f)...) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], m)
		}
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, leitoresProprios) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

// leitoresProprios são os que ficam com leitura própria, com a contagem exata. Também ficam, sem cair na guarda (normalizam
// numa variável antes): migracao/valores.go (planilha de terceiros, com os dois separadores) e conversa/parser.go (número
// falado, milhar por regex).
var leitoresProprios = map[string]arqtest.Excecao{
	"bancos/api/inter.go":   {N: 1, Motivo: "resposta JSON do Inter (any: float64, json.Number ou texto), não número digitado"},
	"relatorios/formula.go": {N: 1, Motivo: "lexer da fórmula do relatório: o token numérico já vem cortado pelo analisador, e a vírgula também separa argumentos (l.fn)"},
	"bancos/api/sicoob.go":  {N: 1, Motivo: "valor do histórico do Sicoob, já casado por regex no formato «1.234,56» e sem os pontos"},
}

// achadosVirgulaAMao acha decimal.NewFromString/RequireFromString cujo argumento é strings.Replace ou strings.ReplaceAll de
// «,» por «.».
func achadosVirgulaAMao(f arqtest.Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || len(c.Args) != 1 || !(chamada(c, "decimal", "NewFromString") || chamada(c, "decimal", "RequireFromString")) {
			return true
		}
		if r, ok := semTrim(c.Args[0]); ok && chamada(r, "num", "Normalizar") {
			out = append(out, arqtest.Achado(f, c.Pos(), "lê número digitado por num.Normalizar + decimal.NewFromString, que aceita notação científica e não limita o tamanho: use num.Dec ou num.Texto (DUP-121)"))
			return true
		}
		r, ok := semTrim(c.Args[0])
		if !ok || len(r.Args) < 3 || !(chamada(r, "strings", "ReplaceAll") || chamada(r, "strings", "Replace")) {
			return true
		}
		if literal(r.Args[1]) == "," && literal(r.Args[2]) == "." {
			out = append(out, arqtest.Achado(f, c.Pos(), "troca vírgula por ponto à mão e recusa «1.234,56»: use num.Dec ou num.Texto (DUP-121)"))
		}
		return true
	})
	return out
}

// achadosVirgulaEmVariavel acha, em cada função, a troca de «,» por «.» atribuída a uma variável (ou a *ptr) que depois é
// argumento de decimal.NewFromString/RequireFromString na mesma função (DUP-121c).
func achadosVirgulaEmVariavel(f arqtest.Fonte) []string {
	var out []string
	for _, d := range f.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		trocadas := map[string]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			a, ok := n.(*ast.AssignStmt)
			if !ok || len(a.Lhs) != len(a.Rhs) {
				return true
			}
			for i, rhs := range a.Rhs {
				if r, ok := semTrim(rhs); ok && (virgulaPorPonto(r) && !tiraMilhar(r) || chamada(r, "num", "Normalizar")) {
					trocadas[types.ExprString(a.Lhs[i])] = true
				}
			}
			return true
		})
		if len(trocadas) == 0 {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) != 1 || !(chamada(c, "decimal", "NewFromString") || chamada(c, "decimal", "RequireFromString")) {
				return true
			}
			if trocadas[types.ExprString(descerTrim(c.Args[0]))] {
				out = append(out, arqtest.Achado(f, c.Pos(), "lê número digitado trocando vírgula por ponto numa variável e recusa «1.234,56»: use num.Dec ou num.Texto (DUP-121c)"))
			}
			return true
		})
	}
	return out
}

func virgulaPorPonto(r *ast.CallExpr) bool {
	return len(r.Args) >= 3 && (chamada(r, "strings", "ReplaceAll") || chamada(r, "strings", "Replace")) && literal(r.Args[1]) == "," && literal(r.Args[2]) == "."
}

// tiraMilhar diz que a troca recebe um texto de onde os pontos já saíram («1.234,56» → «1234,56»).
func tiraMilhar(r *ast.CallExpr) bool {
	i, ok := semTrim(r.Args[0])
	return ok && (chamada(i, "strings", "ReplaceAll") || chamada(i, "strings", "Replace")) && len(i.Args) >= 3 && literal(i.Args[1]) == "." && literal(i.Args[2]) == ""
}

// descerTrim tira os strings.Trim* em volta de uma expressão e devolve o que está dentro.
func descerTrim(e ast.Expr) ast.Expr {
	for {
		c, ok := e.(*ast.CallExpr)
		if !ok || len(c.Args) == 0 {
			return e
		}
		s, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || !strings.HasPrefix(s.Sel.Name, "Trim") || !chamada(c, "strings", s.Sel.Name) {
			return e
		}
		e = c.Args[0]
	}
}

// semTrim desce pelos strings.Trim* em volta do argumento (TrimSpace(ReplaceAll(…)), TrimSuffix(…, "%")) e devolve a
// chamada de dentro.
func semTrim(e ast.Expr) (*ast.CallExpr, bool) {
	for {
		c, ok := e.(*ast.CallExpr)
		if !ok {
			return nil, false
		}
		s, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || !strings.HasPrefix(s.Sel.Name, "Trim") || !chamada(c, "strings", s.Sel.Name) || len(c.Args) == 0 {
			return c, true
		}
		e = c.Args[0]
	}
}

func chamada(c *ast.CallExpr, pacote, nome string) bool {
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != nome {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == pacote
}

func literal(e ast.Expr) string {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return ""
	}
	s, err := strconv.Unquote(b.Value)
	if err != nil {
		return ""
	}
	return s
}

// A guarda reconhece as formas que existiam (ReplaceAll, Replace com contagem, com TrimSpace dentro, RequireFromString) e
// deixa passar o que não é troca de vírgula por ponto.
func TestArquitetura_NumeroDigitadoSoPorNum_Plantado(t *testing.T) {
	src := `package x

import (
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
)

func a(s string) {
	decimal.NewFromString(strings.ReplaceAll(s, ",", "."))
	decimal.NewFromString(strings.Replace(strings.TrimSpace(s), ",", ".", 1))
	decimal.RequireFromString(strings.ReplaceAll(strings.TrimSpace(s), ",", "."))
	decimal.NewFromString(strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", "."))
	decimal.NewFromString(strings.TrimSpace(strings.ReplaceAll(s, ",", ".")))
	decimal.NewFromString(strings.TrimSuffix(strings.TrimSpace(strings.Replace(s, ",", ".", -1)), "%"))
}

func c(s string) {
	t := strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	decimal.NewFromString(t)
}

func d(p *string) {
	*p = strings.Replace(*p, ",", ".", 1)
	decimal.RequireFromString(strings.TrimSpace(*p))
}

func e(s string) {
	t := strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".") // milhar primeiro: leitor de formato fixo
	decimal.NewFromString(t)
	u := strings.ReplaceAll(s, ",", ".") // troca sem uso em NewFromString
	_ = u
	decimal.NewFromString(s)
}

func g(s string) {
	t := num.Normalizar(s)
	decimal.NewFromString(t)
	decimal.NewFromString(num.Normalizar(s))
	u := num.Normalizar(s) // validado por regex própria: sem NewFromString
	_ = u
}

func b(s string) {
	decimal.NewFromString(s)
	decimal.NewFromString(strings.TrimSpace(s))
	decimal.NewFromString(strings.ReplaceAll(s, " ", ""))
	decimal.NewFromString(strings.TrimSpace(strings.ReplaceAll(s, ".", "")))
	strings.ReplaceAll(s, ",", ".")
}
`
	f := arqtest.Plantada(t, "x/x.go", src)
	got := achadosVirgulaAMao(f)
	got = append(got, achadosVirgulaEmVariavel(f)...)
	if len(got) != 10 {
		t.Fatalf("esperava 10 achados (6 em a, 1 em c, 1 em d e 2 em g; nenhum em b nem em e), veio %d: %v", len(got), got)
	}
	for i, linha := range []string{"12", "13", "14", "15", "16", "17", "41", "22", "27", "40"} {
		if want := "x/x.go:" + linha + ":"; len(got[i]) < len(want) || got[i][:len(want)] != want {
			t.Errorf("achado %d = %q, esperava começar por %q", i, got[i], want)
		}
	}
}
