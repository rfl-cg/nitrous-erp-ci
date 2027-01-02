package texto

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// TestNinguemCopiaNulo reprova, fora de platform/texto, uma função `func X(s string) *string` cujo corpo é só
// `if s == "" { return nil }; return &s` (DUP-103): quem precisa disso usa texto.Nulo (ou num.Nz, que apara antes).
func TestNinguemCopiaNulo(t *testing.T) {
	fontes := arqtest.Fontes(t, filepath.Join("..", ".."), arqtest.Opcoes{PularPrefixos: []string{"platform/texto/"}}) // api/internal
	for _, msg := range achadosNulo(fontes) {
		t.Error(msg)
	}
}

func achadosNulo(fontes []arqtest.Fonte) []string {
	var erros []string
	for _, f := range fontes {
		for _, d := range f.Arquivo.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && copiaDeNulo(fn) {
				erros = append(erros, arqtest.Achado(f, fn.Pos(), fn.Name.Name+" copia texto.Nulo: use texto.Nulo (ou num.Nz para aparar antes) (DUP-103)"))
			}
		}
	}
	return erros
}

// copiaDeNulo diz se fn tem a forma `func X(p string) *string { if p == "" { return nil }; return &p }`.
func copiaDeNulo(fn *ast.FuncDecl) bool {
	tp := fn.Type
	if fn.Body == nil || tp.Params == nil || len(tp.Params.List) != 1 || len(tp.Params.List[0].Names) != 1 || tp.Results == nil || len(tp.Results.List) != 1 {
		return false
	}
	p := tp.Params.List[0].Names[0].Name
	if !arqtest.EhIdent(tp.Params.List[0].Type, "string") {
		return false
	}
	if st, ok := tp.Results.List[0].Type.(*ast.StarExpr); !ok || !arqtest.EhIdent(st.X, "string") {
		return false
	}
	if len(fn.Body.List) != 2 {
		return false
	}
	se, ok := fn.Body.List[0].(*ast.IfStmt)
	if !ok || se.Init != nil || se.Else != nil || len(se.Body.List) != 1 {
		return false
	}
	cond, ok := se.Cond.(*ast.BinaryExpr)
	if !ok || cond.Op != token.EQL || !arqtest.EhIdent(cond.X, p) {
		return false
	}
	if lit, ok := cond.Y.(*ast.BasicLit); !ok || lit.Kind != token.STRING || (lit.Value != `""` && lit.Value != "``") {
		return false
	}
	if r, ok := se.Body.List[0].(*ast.ReturnStmt); !ok || len(r.Results) != 1 || !arqtest.EhIdent(r.Results[0], "nil") {
		return false
	}
	r, ok := fn.Body.List[1].(*ast.ReturnStmt)
	if !ok || len(r.Results) != 1 {
		return false
	}
	u, ok := r.Results[0].(*ast.UnaryExpr)
	return ok && u.Op == token.AND && arqtest.EhIdent(u.X, p)
}

// TestGuardaDoNuloPegaCopia prova que a guarda funciona: as cópias plantadas (com outro nome de função e de parâmetro) são
// reprovadas; as variações que fazem outra coisa (aparam, devolvem outro tipo, têm mais passos) passam.
func TestGuardaDoNuloPegaCopia(t *testing.T) {
	copia := arqtest.Plantada(t, "pkg/copia.go", `package pkg
func nuloTexto(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func opcional(v string) *string { if v == "" { return nil }; return &v }
`)
	if erros := achadosNulo([]arqtest.Fonte{copia}); len(erros) != 2 {
		t.Errorf("esperava 2 reprovações, veio %v", erros)
	}
	outras := arqtest.Plantada(t, "pkg/outras.go", `package pkg
import "strings"
func apara(s string) *string { s = strings.TrimSpace(s); if s == "" { return nil }; return &s }
func vazio(s string) *string { if s != "" { return nil }; return &s }
func numero(n int) *int { if n == 0 { return nil }; return &n }
func outro(s, t string) *string { if s == "" { return nil }; return &t }
func sempre(s string) *string { return &s }
`)
	if erros := achadosNulo([]arqtest.Fonte{outras}); len(erros) != 0 {
		t.Errorf("não esperava reprovação: %v", erros)
	}
}
