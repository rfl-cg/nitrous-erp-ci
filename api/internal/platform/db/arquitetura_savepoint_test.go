package db

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-148: «roda uma linha num savepoint» é `db.ComSavepoint` (platform/db/savepoint.go). A cópia à mão (`sp, err := tx.Begin(ctx)`,
// roda, e `_ = sp.Rollback(ctx)` no erro) calava o erro do rollback e repetia o roteiro em 13 lugares. A guarda reprova, fora de
// platform/db, a função que chama `.Begin(ctx)` e também descarta o erro de um `.Rollback(ctx)` com `_ =`.
// Exceção: `//savepoint:ok motivo` (motivo não vazio) na linha do Begin ou na de cima.
const marcadorSavepoint = "savepoint:ok"

// achadosSavepoint devolve um achado por chamada `.Begin(ctx)` de função que também faz `_ = x.Rollback(ctx)`.
func achadosSavepoint(f arqtest.Fonte) []string {
	var out []string
	confere := func(corpo *ast.BlockStmt) {
		var begins []*ast.CallExpr
		descarta := false
		ast.Inspect(corpo, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.CallExpr:
				if s, ok := v.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Begin" && len(v.Args) == 1 && arqtest.EhIdent(v.Args[0], "ctx") {
					begins = append(begins, v)
				}
			case *ast.AssignStmt:
				if len(v.Lhs) == 1 && len(v.Rhs) == 1 && arqtest.EhIdent(v.Lhs[0], "_") {
					if c, ok := v.Rhs[0].(*ast.CallExpr); ok {
						if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Rollback" && len(c.Args) == 1 && arqtest.EhIdent(c.Args[0], "ctx") {
							descarta = true
						}
					}
				}
			}
			return true
		})
		if !descarta {
			return
		}
		for _, b := range begins {
			if !arqtest.Liberada(f, b.Pos(), marcadorSavepoint) {
				out = append(out, arqtest.Achado(f, b.Pos(), "savepoint à mão com `_ = ….Rollback(ctx)`: use db.ComSavepoint (ou `//savepoint:ok motivo`)"))
			}
		}
	}
	for _, d := range f.Arquivo.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
			confere(fn.Body)
		}
	}
	// marcador sem motivo não libera, e a guarda diz isso
	for _, pos := range arqtest.SemMotivo(f.Fset, f.Arquivo, marcadorSavepoint) {
		out = append(out, arqtest.Achado(f, pos, "`//savepoint:ok` sem motivo: escreva por que"))
	}
	return out
}

func TestGuardaSavepointAMao(t *testing.T) {
	fontes := arqtest.Fontes(t, filepath.Join("..", ".."), arqtest.Opcoes{Comentarios: true, PularPrefixos: []string{"platform/db/"}})
	for _, f := range fontes {
		for _, a := range achadosSavepoint(f) {
			t.Error(a)
		}
	}
}

func TestGuardaSavepointPlantada(t *testing.T) {
	casos := []struct {
		nome, corpo string
		acha        int
	}{
		{"begin + _ = Rollback", "func f(ctx C, tx T) {\n\tsp, err := tx.Begin(ctx)\n\t_ = err\n\t_ = sp.Rollback(ctx)\n}", 1},
		{"dentro de laço e de função anônima", "func f(ctx C, tx T) {\n\tfor {\n\t\tg := func() {\n\t\t\tsp, _ := tx.Begin(ctx)\n\t\t\t_ = sp.Rollback(ctx)\n\t\t}\n\t\tg()\n\t}\n}", 1},
		{"dois begins na mesma função", "func f(ctx C, tx T) {\n\ta, _ := tx.Begin(ctx)\n\tb, _ := tx.Begin(ctx)\n\t_ = a.Rollback(ctx)\n\t_ = b.Rollback(ctx)\n}", 2},
		{"rollback com erro tratado", "func f(ctx C, tx T) error {\n\tsp, _ := tx.Begin(ctx)\n\tif err := sp.Rollback(ctx); err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}", 0},
		{"rollback em defer sem descartar", "func f(ctx C, tx T) {\n\tsp, _ := tx.Begin(ctx)\n\tdefer sp.Rollback(ctx)\n}", 0},
		{"só rollback descartado, sem begin", "func f(ctx C, sp T) {\n\t_ = sp.Rollback(ctx)\n}", 0},
		{"begin sem rollback", "func f(ctx C, tx T) {\n\tsp, _ := tx.Begin(ctx)\n\t_ = sp.Commit(ctx)\n}", 0},
		{"outra função tem o rollback", "func f(ctx C, tx T) {\n\ttx.Begin(ctx)\n}\n\nfunc g(ctx C, sp T) {\n\t_ = sp.Rollback(ctx)\n}", 0},
		{"Begin com outro argumento", "func f(ctx C, tx T) {\n\ttx.Begin(opts)\n\t_ = tx.Rollback(ctx)\n}", 0},
		{"liberado na linha de cima", "func f(ctx C, tx T) {\n\t//savepoint:ok transação real em outra conexão\n\tsp, _ := tx.Begin(ctx)\n\t_ = sp.Rollback(ctx)\n}", 0},
		{"liberado na mesma linha", "func f(ctx C, tx T) {\n\tsp, _ := tx.Begin(ctx) // savepoint:ok transação real em outra conexão\n\t_ = sp.Rollback(ctx)\n}", 0},
		{"marcador sem motivo não libera", "func f(ctx C, tx T) {\n\tsp, _ := tx.Begin(ctx) //savepoint:ok\n\t_ = sp.Rollback(ctx)\n}", 2}, // o Begin e o marcador vazio
		{"marcador longe não libera", "func f(ctx C, tx T) {\n\t//savepoint:ok motivo\n\n\tsp, _ := tx.Begin(ctx)\n\t_ = sp.Rollback(ctx)\n}", 1},
		{"texto em comentário", "// sp, _ := tx.Begin(ctx); _ = sp.Rollback(ctx)\nfunc f() {}", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := arqtest.Plantada(t, "x.go", "package x\n\n"+c.corpo+"\n")
			if got := achadosSavepoint(f); len(got) != c.acha {
				t.Errorf("achou %v, queria %d", got, c.acha)
			}
		})
	}
}

// QUAL-30: o SQL cru de savepoint (`tx.Exec(ctx, "SAVEPOINT x")`, `b.Queue(…"ROLLBACK TO SAVEPOINT x")`) também é savepoint à mão,
// e a guarda acima não vê. Esta lê os literais de texto que começam com SAVEPOINT, ROLLBACK TO SAVEPOINT ou RELEASE SAVEPOINT
// (depois de `strings.TrimSpace`, sem diferença de caixa) fora de platform/db e exige `//savepoint:ok motivo` na linha ou na de
// cima. Limite declarado: texto montado por concatenação (`"SAVE"+"POINT"`) não é visto. O marcador sem motivo já é reprovado
// por TestGuardaSavepointAMao; aqui ele só não libera.
var prefixosSavepointSQL = []string{"SAVEPOINT ", "ROLLBACK TO SAVEPOINT ", "RELEASE SAVEPOINT "}

func ehSavepointSQL(texto string) bool {
	up := strings.ToUpper(strings.TrimSpace(texto))
	for _, p := range prefixosSavepointSQL {
		if strings.HasPrefix(up, p) {
			return true
		}
	}
	return false
}

// achadosSavepointSQL devolve um achado por literal de savepoint em SQL que não está liberado.
func achadosSavepointSQL(f arqtest.Fonte) []string {
	var out []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		texto, err := strconv.Unquote(lit.Value)
		if err != nil || !ehSavepointSQL(texto) {
			return true
		}
		if !arqtest.Liberada(f, lit.Pos(), marcadorSavepoint) {
			out = append(out, arqtest.Achado(f, lit.Pos(), "SQL de savepoint à mão: use db.ComSavepoint (ou `//savepoint:ok motivo` se não couber)"))
		}
		return true
	})
	return out
}

func TestGuardaSavepointSQL(t *testing.T) {
	fontes := arqtest.Fontes(t, filepath.Join("..", ".."), arqtest.Opcoes{Comentarios: true, PularPrefixos: []string{"platform/db/"}})
	for _, f := range fontes {
		for _, a := range achadosSavepointSQL(f) {
			t.Error(a)
		}
	}
}

func TestGuardaSavepointSQLPlantada(t *testing.T) {
	casos := []struct {
		nome, corpo string
		acha        int
	}{
		{"SAVEPOINT com Exec", "func f(ctx C, tx T) {\n\ttx.Exec(ctx, \"SAVEPOINT a\")\n}", 1},
		{"ROLLBACK TO SAVEPOINT com crase no Queue", "func f(b B) {\n\tb.Queue(`ROLLBACK TO SAVEPOINT a`)\n}", 1},
		{"RELEASE SAVEPOINT", "func f(b B) {\n\tb.Queue(\"RELEASE SAVEPOINT a\")\n}", 1},
		{"espaço antes e caixa baixa", "func f(tx T) {\n\ttx.Exec(ctx, \"  savepoint a\")\n}", 1},
		{"SELECT com o nome não é savepoint", "func f(tx T) {\n\ttx.Exec(ctx, \"SELECT savepoint_nome FROM t\")\n}", 0},
		{"palavra em comentário", "// SAVEPOINT a\nfunc f() {}", 0},
		{"SAVEPOINT no meio do texto não conta", "func f(tx T) {\n\ttx.Exec(ctx, \"CALL x('SAVEPOINT a')\")\n}", 0},
		{"liberado na linha de cima", "func f(tx T) {\n\t//savepoint:ok motivo\n\ttx.Exec(ctx, \"SAVEPOINT a\")\n}", 0},
		{"liberado na mesma linha", "func f(tx T) {\n\ttx.Exec(ctx, \"SAVEPOINT a\") // savepoint:ok motivo\n}", 0},
		{"marcador sem motivo não libera", "func f(tx T) {\n\ttx.Exec(ctx, \"SAVEPOINT a\") //savepoint:ok\n}", 1},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := arqtest.Plantada(t, "x.go", "package x\n\n"+c.corpo+"\n")
			if got := achadosSavepointSQL(f); len(got) != c.acha {
				t.Errorf("achou %v, queria %d", got, c.acha)
			}
		})
	}
}
