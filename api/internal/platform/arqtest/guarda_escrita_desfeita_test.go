package arqtest

import (
	"go/ast"
	"path/filepath"
	"strings"
	"testing"
)

// escritaIgnorada devolve «arquivo:linha: msg» para cada `_, _ = x.Exec(...)` e `_, _ = x.Emitir(...)` de f que não está liberada
// por `//ignora:ok motivo` (ROB-58). Jogar fora o erro de um Exec esconde uma escrita desfeita: dentro de `db.Tx`, o `return err` seguinte
// dá rollback e o UPDATE nunca grava; fora dela, a falha some sem log. Quem precisa gravar a falha faz fora da transação; quem
// ignora de propósito (melhor esforço) escreve o motivo. Emitir (fiscal) tem a mesma regra: o resultado da emissão não some.
func escritaIgnorada(f Fonte) []string {
	var achados []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Rhs) != 1 || len(a.Lhs) != 2 {
			return true
		}
		for _, l := range a.Lhs {
			if id, ok := l.(*ast.Ident); !ok || id.Name != "_" {
				return true
			}
		}
		c, ok := a.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Exec" && sel.Sel.Name != "Emitir") {
			return true
		}
		if !Liberada(f, a.Pos(), "ignora:ok") {
			achados = append(achados, Achado(f, a.Pos(), "o erro de "+sel.Sel.Name+" foi jogado fora com `_, _ =`: trate-o (log ou retorno) ou escreva `//ignora:ok motivo` (ROB-58)"))
		}
		return true
	})
	return achados
}

func TestGuardaEscritaIgnoradaReconheceOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"Exec ignorado", "package x\nfunc f(tx T) {\n\t_, _ = tx.Exec(ctx, `UPDATE a SET b = 1`)\n}\n", 1},
		{"Emitir ignorado", "package x\nfunc f(s S) {\n\t_, _ = s.Emitir(ctx, 1, id)\n}\n", 1},
		{"erro tratado", "package x\nfunc f(tx T) error {\n\t_, err := tx.Exec(ctx, `UPDATE a SET b = 1`)\n\treturn err\n}\n", 0},
		{"só o resultado ignorado", "package x\nfunc f(tx T) error {\n\tif _, err := tx.Exec(ctx, `x`); err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n", 0},
		{"liberado com motivo (linha de cima)", "package x\nfunc f(tx T) {\n\t//ignora:ok melhor esforço\n\t_, _ = tx.Exec(ctx, `SELECT 1`)\n}\n", 0},
		{"liberado com motivo (mesma linha)", "package x\nfunc f(tx T) {\n\t_, _ = tx.Exec(ctx, `SELECT 1`) //ignora:ok melhor esforço\n}\n", 0},
		{"liberado sem motivo", "package x\nfunc f(tx T) {\n\t//ignora:ok\n\t_, _ = tx.Exec(ctx, `SELECT 1`)\n}\n", 1},
		{"outro método", "package x\nfunc f(w W) {\n\t_, _ = w.Write(b)\n}\n", 0},
		{"só em comentário ou texto", "package x\n// _, _ = tx.Exec(ctx, `x`)\nvar s = \"_, _ = tx.Exec(ctx, x)\"\n", 0},
		{"dentro de closure de Tx", "package x\nfunc f(db D) {\n\t_ = db.Tx(ctx, func(tx T) error {\n\t\t_, _ = tx.Exec(ctx, `UPDATE a SET b = 1`)\n\t\treturn err\n\t})\n}\n", 1},
	}
	for _, c := range casos {
		if got := escritaIgnorada(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// escritaIgnoradaExcecoes lista os arquivos liberados da guarda, com a contagem exata e o motivo.
var escritaIgnoradaExcecoes = map[string]Excecao{
	"cadastros/migracao_lote.go": {N: 2, Motivo: "o ROLLBACK/RELEASE SAVEPOINT depois de um erro do lote é melhor esforço; o item 586 (savepoint) troca por tratamento"},
}

// TestArquiteturaNinguemIgnoraOErroDeExecOuEmitir percorre api/internal (menos testes e arquivos `*fake*`). Exceção nova: marcador
// `//ignora:ok motivo` na linha ou na de cima.
func TestArquiteturaNinguemIgnoraOErroDeExecOuEmitir(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		if strings.Contains(filepath.Base(f.Rel), "fake") {
			continue
		}
		for _, a := range escritaIgnorada(f) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], a)
		}
	}
	for _, rel := range ConfereExcecoes(t, achou, escritaIgnoradaExcecoes) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}
