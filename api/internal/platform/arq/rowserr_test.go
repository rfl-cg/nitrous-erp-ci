package arq

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"reflect"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// Guarda de robustez (ROB-03): `for rows.Next()` sem `rows.Err()` depois do laço trata uma queda de conexão no meio da leitura
// como se fossem todos os dados, e a tela ou o arquivo sai incompleto sem erro. Todo laço (ou `if !rows.Next()`) sobre pgx.Rows
// precisa conferir rows.Err() nas instruções seguintes do mesmo bloco (no caso do `if`, também dentro do próprio corpo).
// Laço sobre outro iterador (excelize etc.) leva `//rowserr:ok motivo` na linha do `for` ou na de cima.
func TestLacoDeRowsConfereErr(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Comentarios: true}) {
		for _, m := range achadosRowsErr(src.Fset, src.Arquivo) {
			t.Error(m)
		}
	}
}

// achadosRowsErr devolve as violações de um arquivo. Percorre todo o arquivo, então pega também func literal em
// `var x = func() {...}` no nível do pacote.
func achadosRowsErr(fset *token.FileSet, f *ast.File) []string {
	var out []string
	isentas := map[int]bool{}
	for l := range arqtest.LinhasMarcadas(fset, f, "rowserr:ok") {
		isentas[l], isentas[l+1] = true, true
	}
	for _, pos := range arqtest.SemMotivo(fset, f, "rowserr:ok") {
		out = append(out, fset.Position(pos).String()+": //rowserr:ok sem motivo")
	}
	lista := func(stmts []ast.Stmt) {
		for i, st := range stmts {
			var cond ast.Node
			var corpo *ast.BlockStmt
			switch x := st.(type) {
			case *ast.ForStmt:
				cond = x.Cond
			case *ast.IfStmt:
				cond, corpo = x.Cond, x.Body
			default:
				continue
			}
			nome := receptorEm(cond, "Next")
			if nome == "" || isentas[fset.Position(st.Pos()).Line] {
				continue
			}
			achou := false
			if corpo != nil {
				achou = receptorEm(corpo, "Err") == nome
			}
			for _, depois := range stmts[i+1:] {
				if achou || proximoLaco(depois) == nome {
					break // o Err precisa vir antes do próximo laço sobre o mesmo rows
				}
				achou = receptorEm(depois, "Err") == nome
			}
			if !achou {
				out = append(out, fset.Position(st.Pos()).String()+": "+nome+".Next() sem "+nome+".Err() depois (confira o erro ou marque //rowserr:ok motivo)")
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch b := n.(type) {
		case *ast.BlockStmt:
			lista(b.List)
		case *ast.CaseClause:
			lista(b.Body)
		case *ast.CommClause:
			lista(b.Body)
		}
		return true
	})
	return out
}

// proximoLaco devolve o receptor do Next() na condição de um for/if, ou "".
func proximoLaco(st ast.Stmt) string {
	switch x := st.(type) {
	case *ast.ForStmt:
		return receptorEm(x.Cond, "Next")
	case *ast.IfStmt:
		return receptorEm(x.Cond, "Next")
	}
	return ""
}

// receptorEm procura, dentro de n (sem entrar em func literal), uma chamada x.metodo() e devolve «x» como texto
// (identificador ou seletor de qualquer profundidade); "" se não houver.
func receptorEm(n ast.Node, metodo string) string {
	achou := ""
	if n == nil || reflect.ValueOf(n).IsNil() {
		return ""
	}
	ast.Inspect(n, func(m ast.Node) bool {
		if _, ok := m.(*ast.FuncLit); ok || achou != "" {
			return false
		}
		if c, ok := m.(*ast.CallExpr); ok {
			if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == metodo && len(c.Args) == 0 {
				achou = types.ExprString(s.X)
			}
		}
		return true
	})
	return achou
}

func TestGuardaRowsErrAutoTeste(t *testing.T) {
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"ok", `func f() { for rows.Next() {}; if err := rows.Err(); err != nil {} }`, 0},
		{"sem Err", `func f() { for rows.Next() {} }`, 1},
		{"dois laços, um Err", `func f() { for rows.Next() {}; for rows.Next() {}; _ = rows.Err() }`, 1},
		{"dois laços, dois Err", `func f() { for rows.Next() {}; _ = rows.Err(); for rows.Next() {}; _ = rows.Err() }`, 0},
		{"condição composta", `func f() { for ok && rows.Next() {} }`, 1},
		{"seletor fundo", `func f() { for s.q.rows.Next() {} }`, 1},
		{"seletor fundo ok", `func f() { for s.q.rows.Next() {}; _ = s.q.rows.Err() }`, 0},
		{"Err em func literal alheia", `func f() { for rows.Next() {}; g := func() { _ = rows.Err() }; _ = g }`, 1},
		{"if !Next com Err no corpo", `func f() { if !rows.Next() { if err := rows.Err(); err != nil {}; return } }`, 0},
		{"if !Next sem Err", `func f() { if !rows.Next() { return } }`, 1},
		{"func literal no pacote", `var x = func() { for rows.Next() {} }`, 1},
		{"exceção com motivo", "func f() {\n//rowserr:ok excelize\nfor it.Next() {} }", 0},
		{"exceção sem motivo", "func f() {\n//rowserr:ok\nfor it.Next() {} }", 2},
	}
	for _, c := range casos {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", "package x\n"+c.corpo, parser.ParseComments)
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if got := achadosRowsErr(fset, f); len(got) != c.quer {
			t.Errorf("%s: esperava %d achado(s), veio %v", c.nome, c.quer, got)
		}
	}
}
