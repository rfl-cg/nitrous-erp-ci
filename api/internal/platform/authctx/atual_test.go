package authctx

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

func TestAtual(t *testing.T) {
	t.Run("sem principal devolve o valor zero", func(t *testing.T) {
		p := Atual(context.Background())
		if p.Nome != "" || len(p.Perms) != 0 || p.TenantID.String() != "00000000-0000-0000-0000-000000000000" {
			t.Fatalf("esperava o valor zero, veio %+v", p)
		}
		if _, ok := From(context.Background()); ok {
			t.Fatal("From deveria seguir dizendo que não há sessão")
		}
	})
	t.Run("com principal devolve o mesmo que From", func(t *testing.T) {
		ctx := With(context.Background(), Principal{Nome: "Ana", Perms: []string{"*"}})
		got, want := Atual(ctx), Principal{Nome: "Ana", Perms: []string{"*"}}
		if got.Nome != want.Nome || len(got.Perms) != 1 {
			t.Fatalf("got %+v", got)
		}
	})
}

// soCampo diz se e é só `p` ou `p.Campo` (sem conta nem chamada: aí já é regra de quem escreveu, não um leitor).
func soCampo(e ast.Expr) bool {
	if sel, ok := e.(*ast.SelectorExpr); ok {
		e = sel.X
	}
	_, ok := e.(*ast.Ident)
	return ok
}

// leitorLocal devolve as posições das funções de f (sem receptor) com um único parâmetro e cujo corpo só lê o
// Principal por authctx.From (`p, _ := authctx.From(ctx); return p` ou `return p.Campo`). O padrão é authctx.Atual.
func leitorLocal(fset *token.FileSet, f *ast.File) []string {
	var achados []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || fn.Type.Params.NumFields() != 1 || len(fn.Body.List) == 0 || len(fn.Body.List) > 2 {
			continue
		}
		chamadas := 0
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if arqtest.EhSeletor(c.Fun, "authctx", "From") {
					chamadas++
				}
				return true
			}
			return true
		})
		if chamadas != 1 {
			continue
		}
		// `p, _ := authctx.From(ctx)` + um return, ou só `return` de algo sem outra chamada.
		if _, atrib := fn.Body.List[0].(*ast.AssignStmt); !atrib {
			continue
		}
		if len(fn.Body.List) == 2 {
			ret, ok := fn.Body.List[1].(*ast.ReturnStmt)
			if !ok || len(ret.Results) != 1 || !soCampo(ret.Results[0]) {
				continue
			}
		}
		achados = append(achados, fset.Position(fn.Pos()).String())
	}
	return achados
}

func TestGuardaDoLeitorLocalEnxergaOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"principal local", "package x\nfunc principal(ctx context.Context) authctx.Principal {\n\tp, _ := authctx.From(ctx)\n\treturn p\n}\n", 1},
		{"só o nome", "package x\nfunc nomeDe(ctx context.Context) string {\n\tp, _ := authctx.From(ctx)\n\treturn p.Nome\n}\n", 1},
		{"uma linha", "package x\nfunc quem(ctx context.Context) authctx.Principal { p, _ := authctx.From(ctx); return p }\n", 1},
		{"usa o ok e devolve erro", "package x\nfunc quem(ctx context.Context) (authctx.Principal, error) {\n\tp, ok := authctx.From(ctx)\n\tif !ok {\n\t\treturn p, nil\n\t}\n\treturn p, nil\n}\n", 0},
		{"mais de um parâmetro", "package x\nfunc quem(ctx context.Context, x int) authctx.Principal {\n\tp, _ := authctx.From(ctx)\n\treturn p\n}\n", 0},
		{"método", "package x\nfunc (s *S) quem(ctx context.Context) authctx.Principal {\n\tp, _ := authctx.From(ctx)\n\treturn p\n}\n", 0},
		{"conta sobre o campo", "package x\nfunc veTodos(ctx context.Context) bool {\n\tp, _ := authctx.From(ctx)\n\treturn p.Tipo == \"usuario\" && perms.Has(ctx, X)\n}\n", 0},
		{"com regra no corpo", "package x\nfunc nomeAtor(ctx context.Context) string {\n\tp, _ := authctx.From(ctx)\n\tif p.Nome == \"\" {\n\t\treturn \"Sistema\"\n\t}\n\treturn p.Nome\n}\n", 0},
	}
	for _, c := range casos {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", c.src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := leitorLocal(fset, f); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestArquiteturaSemLeitorLocalDoPrincipal reprova uma nova função local que só lê o Principal do contexto.
func TestArquiteturaSemLeitorLocalDoPrincipal(t *testing.T) {
	raiz := filepath.Join("..", "..")
	var achados []string
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{}) {
		achados = append(achados, leitorLocal(src.Fset, src.Arquivo)...)
	}
	if len(achados) > 0 {
		t.Errorf("use authctx.Atual(ctx) em vez de função local que só lê authctx.From em: %v", achados)
	}
}

// ignoraOk devolve as posições de `x, _ := authctx.From(…)` (ou `x, _ = …`) em f, fora das liberadas por `// authctx:ok motivo`
// na mesma linha ou na de cima: descartar o `ok` é o authctx.Atual com mais ruído (DUP-62).
func ignoraOk(f arqtest.Fonte) []string {
	var achados []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 2 || len(a.Rhs) != 1 {
			return true
		}
		if !arqtest.EhIdent(a.Lhs[1], "_") {
			return true
		}
		c, ok := a.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		if !arqtest.EhSeletor(c.Fun, "authctx", "From") {
			return true
		}
		if !arqtest.Liberada(f, a.Pos(), "authctx:ok ") {
			achados = append(achados, arqtest.Achado(f, a.Pos(), "authctx.From com o ok descartado"))
		}
		return true
	})
	return achados
}

func TestArquiteturaIgnoraOkReconhece(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"declara", "package x\nfunc f(ctx context.Context) {\n\tp, _ := authctx.From(ctx)\n\t_ = p\n}\n", 1},
		{"atribui", "package x\nfunc f(ctx context.Context) {\n\tvar p Principal\n\tp, _ = authctx.From(ctx)\n\t_ = p\n}\n", 1},
		{"dentro do if", "package x\nfunc f(ctx context.Context) {\n\tif p, _ := authctx.From(ctx); p.Nome != \"\" {\n\t}\n}\n", 1},
		{"liberada com motivo", "package x\nfunc f(ctx context.Context) {\n\t// authctx:ok rota pública\n\tp, _ := authctx.From(ctx)\n\t_ = p\n}\n", 0},
		{"marcador sem motivo", "package x\nfunc f(ctx context.Context) {\n\t// authctx:ok \n\tp, _ := authctx.From(ctx)\n\t_ = p\n}\n", 1},
		{"lê o ok", "package x\nfunc f(ctx context.Context) {\n\tp, ok := authctx.From(ctx)\n\t_, _ = p, ok\n}\n", 0},
		{"Atual", "package x\nfunc f(ctx context.Context) {\n\tp := authctx.Atual(ctx)\n\t_ = p\n}\n", 0},
	}
	for _, c := range casos {
		if got := ignoraOk(arqtest.Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestArquiteturaSemOkDescartado reprova `p, _ := authctx.From(ctx)` no código de produção: use authctx.Atual(ctx).
func TestArquiteturaSemOkDescartado(t *testing.T) {
	var achados []string
	for _, src := range arqtest.Fontes(t, filepath.Join("..", ".."), arqtest.Opcoes{Comentarios: true, PularPrefixos: []string{"platform/authctx/"}}) {
		achados = append(achados, ignoraOk(src)...)
	}
	if len(achados) > 0 {
		t.Errorf("use authctx.Atual(ctx) em vez de descartar o ok (ou `// authctx:ok motivo`): %v", achados)
	}
}
