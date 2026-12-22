package espera

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// pausasNaMao devolve a posição de cada `select` que é só uma pausa escrita à mão: exatamente dois `case`, um `<-x.Done()` e um
// `<-time.After(...)`. Um `select` com outro canal (resultado, tick, sinal) não é pausa e fica de fora; `// espera:ok motivo`
// na linha do `select` ou na linha de cima isenta o que tiver motivo real (o laço de platform/jobs, que é o próprio relógio).
func pausasNaMao(fset *token.FileSet, f *ast.File) []token.Position {
	isento := map[int]bool{}
	for l := range arqtest.LinhasMarcadas(fset, f, "espera:ok") {
		isento[l], isento[l+1] = true, true
	}
	var achados []token.Position
	ast.Inspect(f, func(n ast.Node) bool {
		s, ok := n.(*ast.SelectStmt)
		if !ok || len(s.Body.List) != 2 {
			return true
		}
		var done, after bool
		for _, c := range s.Body.List {
			cc := c.(*ast.CommClause)
			var e ast.Expr
			switch st := cc.Comm.(type) {
			case *ast.ExprStmt:
				e = st.X
			case *ast.AssignStmt:
				if len(st.Rhs) == 1 {
					e = st.Rhs[0]
				}
			}
			u, ok := e.(*ast.UnaryExpr)
			if !ok || u.Op != token.ARROW {
				return true
			}
			call, ok := u.X.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch {
			case sel.Sel.Name == "Done" && len(call.Args) == 0:
				done = true
			case arqtest.EhSeletor(sel, "time", "After"):
				after = true
			}
		}
		if p := fset.Position(s.Pos()); done && after && !isento[p.Line] {
			achados = append(achados, p)
		}
		return true
	})
	return achados
}

func TestPausasNaMaoReconhece(t *testing.T) {
	const fonte = `package x

import (
	"context"
	"time"
)

func a(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
	}
}

func b(ctx context.Context) error {
	select {
	case <-time.After(time.Second):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func c(ctx context.Context, r chan int) {
	select {
	case <-ctx.Done():
	case <-r:
	case <-time.After(time.Second):
	}
}

func d(ctx context.Context, r chan int) {
	select {
	case <-r:
	case <-time.After(time.Second):
	}
}

func e(ctx context.Context) {
	// espera:ok relógio do laço periódico
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
	}
}

func f(ctx context.Context) {
	// espera:ok
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
	}
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", fonte, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var linhas []int
	for _, p := range pausasNaMao(fset, f) {
		linhas = append(linhas, p.Line)
	}
	// a (9) e b (16) reprovam; c e d têm outro canal; e tem motivo; f não tem motivo e reprova.
	if len(linhas) != 3 || linhas[0] != 9 || linhas[1] != 16 || linhas[2] != 49 {
		t.Fatalf("linhas = %v, esperava 9, 16 e 49 (o f, marcador sem motivo)", linhas)
	}
}

// TestArquiteturaSemPausaNaMao: toda pausa que respeita o contexto passa por espera.Dormir (DUP-59). A guarda de `time.Sleep` é
// scripts/check-go-externo.mjs; esta cobre a outra forma de escrever a mesma espera.
func TestArquiteturaSemPausaNaMao(t *testing.T) {
	raiz := filepath.Join("..", "..")
	var achados []string
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/espera/"}, Comentarios: true}) {
		for _, pos := range pausasNaMao(src.Fset, src.Arquivo) {
			achados = append(achados, pos.String())
		}
	}
	if len(achados) > 0 {
		t.Errorf("use espera.Dormir(ctx, d) em vez de select com ctx.Done() e time.After (ou `// espera:ok motivo`) em: %v", achados)
	}
}
