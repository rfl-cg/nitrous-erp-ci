package num

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"testing"
	"time"

	"nitrous/api/internal/platform/arqtest"
)

func TestTempoOuNil(t *testing.T) {
	if TempoOuNil(time.Time{}) != nil {
		t.Fatal("data zerada deve virar nil")
	}
	d := time.Date(2026, 12, 8, 10, 30, 0, 0, time.UTC)
	p := TempoOuNil(d)
	if p == nil || !p.Equal(d) {
		t.Fatalf("TempoOuNil(%v)=%v", d, p)
	}
}

// DUP-112: «data zero vira NULL» tem dono único (num.TempoOuNil, ao lado de UUIDOuNil). Uma função com a mesma forma fora
// daqui (um parâmetro time.Time e o corpo «se zero, nil; senão &t» ou «t») é cópia e reprova.
func TestArquitetura_TempoZeroSoNumTempoOuNil(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/num/"}}) {
		for _, achado := range achadosTempoNulo(src) {
			t.Error(achado + ": use num.TempoOuNil em vez de copiar a regra «data zero vira NULL»")
		}
	}
}

// O caso plantado: a guarda reconhece as duas formas da cópia e deixa passar o que não é a regra.
func TestGuardaTempoNuloPlantada(t *testing.T) {
	casos := map[string]struct {
		src    string
		achado int
	}{
		"ponteiro":    {"package x\nimport \"time\"\nfunc f(t time.Time) *time.Time {\n\tif t.IsZero() {\n\t\treturn nil\n\t}\n\treturn &t\n}\n", 1},
		"any":         {"package x\nimport \"time\"\nfunc f(t time.Time) any {\n\tif t.IsZero() {\n\t\treturn nil\n\t}\n\treturn t\n}\n", 1},
		"outro corpo": {"package x\nimport \"time\"\nfunc f(t time.Time) *time.Time {\n\tif t.IsZero() {\n\t\treturn nil\n\t}\n\tu := t.UTC()\n\treturn &u\n}\n", 0},
		"outro tipo":  {"package x\nimport \"time\"\nfunc f(c struct{ T time.Time }) *time.Time {\n\tif c.T.IsZero() {\n\t\treturn nil\n\t}\n\treturn &c.T\n}\n", 0},
	}
	for nome, c := range casos {
		f := arqtest.Plantada(t, "x.go", c.src)
		if got := len(achadosTempoNulo(f)); got != c.achado {
			t.Errorf("%s: achados=%d, quer %d", nome, got, c.achado)
		}
	}
}

// achadosTempoNulo devolve as funções de um arquivo com a forma da regra «zero vira nil».
func achadosTempoNulo(f arqtest.Fonte) []string {
	if f.Arquivo == nil {
		return nil
	}
	var out []string
	for _, d := range f.Arquivo.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if ok && formaTempoNulo(fd) {
			out = append(out, arqtest.Achado(f, fd.Pos(), "função "+fd.Name.Name))
		}
	}
	return out
}

func formaTempoNulo(fd *ast.FuncDecl) bool {
	if fd.Recv != nil || fd.Body == nil || fd.Type.Params == nil || fd.Type.Results == nil {
		return false
	}
	ps, rs := fd.Type.Params.List, fd.Type.Results.List
	if len(ps) != 1 || len(ps[0].Names) != 1 || !arqtest.EhSeletor(ps[0].Type, "time", "Time") || len(rs) != 1 || len(rs[0].Names) != 0 {
		return false
	}
	nome := ps[0].Names[0].Name
	res := rs[0].Type
	ponteiro, ok := res.(*ast.StarExpr)
	ehPonteiro := ok && arqtest.EhSeletor(ponteiro.X, "time", "Time")
	ehAny := arqtest.EhIdent(res, "any")
	if !ehPonteiro && !ehAny {
		return false
	}
	st := fd.Body.List
	if len(st) != 2 {
		return false
	}
	se, ok := st[0].(*ast.IfStmt)
	if !ok || se.Init != nil || se.Else != nil || len(se.Body.List) != 1 || !ehZeroNil(se, nome) {
		return false
	}
	ret, ok := st[1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	switch r := ret.Results[0].(type) {
	case *ast.UnaryExpr:
		return r.Op == token.AND && arqtest.EhIdent(r.X, nome)
	case *ast.Ident:
		return r.Name == nome
	}
	return false
}

func ehZeroNil(se *ast.IfStmt, nome string) bool {
	call, ok := se.Cond.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "IsZero" || !arqtest.EhIdent(sel.X, nome) {
		return false
	}
	ret, ok := se.Body.List[0].(*ast.ReturnStmt)
	return ok && len(ret.Results) == 1 && arqtest.EhIdent(ret.Results[0], "nil")
}
