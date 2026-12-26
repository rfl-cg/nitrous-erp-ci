package arq

import (
	"go/ast"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// Guarda de robustez (ROB-51): `_ = tx.QueryRow(...).Scan(...)` joga fora o erro da leitura. Em transação do Postgres esse erro não é só
// «não achei»: cancelamento do contexto, timeout e `25P02` («transação abortada») também passam por ali, e o fluxo seguiria com o valor
// zero como se fosse dado. Linha que pode não existir usa `db.Opcional` (sem linha devolve `false, nil`; erro de verdade volta).
// Exceção com `//scan:ok motivo` na linha ou na de cima. A lista nasceu vazia e não deve crescer sem motivo escrito.
func TestSemScanQueryRowIgnorandoErro(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Comentarios: true}) {
		for _, m := range achadosScanIgnorado(src) {
			t.Error(m)
		}
	}
}

func achadosScanIgnorado(src arqtest.Fonte) []string {
	var out []string
	for _, pos := range arqtest.SemMotivo(src.Fset, src.Arquivo, "scan:ok") {
		out = append(out, arqtest.Achado(src, pos, "//scan:ok sem motivo"))
	}
	ast.Inspect(src.Arquivo, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Rhs) != 1 || !soBranco(a.Lhs) || !ehQueryRowScan(a.Rhs[0]) || arqtest.Liberada(src, a.Pos(), "scan:ok") {
			return true
		}
		out = append(out, arqtest.Achado(src, a.Pos(), "`_ = ….QueryRow(…).Scan(…)` ignora o erro: use db.Opcional (ou marque //scan:ok motivo)"))
		return true
	})
	return out
}

// soBranco diz se todos os lados esquerdos são `_`.
func soBranco(lhs []ast.Expr) bool {
	for _, e := range lhs {
		if id, ok := e.(*ast.Ident); !ok || id.Name != "_" {
			return false
		}
	}
	return len(lhs) > 0
}

// ehQueryRowScan reconhece `<qualquer>.QueryRow(...).Scan(...)`.
func ehQueryRowScan(e ast.Expr) bool {
	scan, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := scan.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Scan" {
		return false
	}
	q, ok := sel.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	qs, ok := q.Fun.(*ast.SelectorExpr)
	return ok && qs.Sel.Name == "QueryRow"
}

func TestGuardaScanIgnoradoReconhecePlantada(t *testing.T) {
	const cab = "package x\nfunc f() {\n"
	casos := []struct {
		nome, corpo string
		achados     int
	}{
		{"acha", "_ = tx.QueryRow(ctx, `SELECT 1`).Scan(&n)\n", 1},
		{"acha com db aninhado", "_ = s.db.Sys.QueryRow(ctx, `SELECT 1`, a).Scan(&n, &m)\n", 1},
		{"libera com motivo na linha de cima", "//scan:ok o valor é só dica de tela\n_ = tx.QueryRow(ctx, `SELECT 1`).Scan(&n)\n", 0},
		{"libera com motivo na mesma linha", "_ = tx.QueryRow(ctx, `SELECT 1`).Scan(&n) //scan:ok dica\n", 0},
		{"marcador sem motivo não libera", "//scan:ok\n_ = tx.QueryRow(ctx, `SELECT 1`).Scan(&n)\n", 2},
		{"não acha Close", "_ = x.Close()\n", 0},
		{"não acha Scan com erro tratado", "if err := tx.QueryRow(ctx, `SELECT 1`).Scan(&n); err != nil {\n}\n", 0},
		{"não acha atribuição a variável", "err := tx.QueryRow(ctx, `SELECT 1`).Scan(&n)\n_ = err\n", 0},
	}
	for _, c := range casos {
		if got := achadosScanIgnorado(arqtest.Plantada(t, c.nome+".go", cab+c.corpo+"}\n")); len(got) != c.achados {
			t.Errorf("%s: esperava %d achado(s), veio %d: %v", c.nome, c.achados, len(got), got)
		}
	}
}
