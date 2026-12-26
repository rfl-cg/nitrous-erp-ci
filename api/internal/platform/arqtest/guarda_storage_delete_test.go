package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// chamaDelete diz se e é `<expr>.Delete(<ctx>, ...)` com dois ou mais argumentos: o critério da guarda, sem tipos (um `m.Delete(k)` de
// mapa ou de outro tipo, com um argumento só, não conta).
func chamaDelete(e ast.Expr) (*ast.CallExpr, bool) {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) < 2 {
		return nil, false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Delete" {
		return nil, false
	}
	return c, true
}

// metodoDelete diz se e é o método guardado sem chamar (`st.Delete`), que esconde a chamada: `f := st.Delete; f(ctx, k)`.
func metodoDelete(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Delete"
}

// deleteIgnorado devolve «arquivo:linha: msg» para cada Delete do armazenamento de f cujo erro não é visto e que não está liberado por
// `//storage:ok motivo` (ROB-66, QUAL-33). Jogar fora o erro de Delete deixa arquivo órfão (foto, XML do contador, comprovante) sem nenhum
// registro; apagar dentro da transação perde o arquivo se ela desfizer. Quem apaga usa storage.Remover, chamado depois do commit, que
// ignora «já não existe» e registra o resto (Sentry e log). Reprova, sem tipos, qualquer `<expr>.Delete(<ctx>, ...)` com dois ou mais
// argumentos que seja: `_ = x.Delete(...)`; instrução solta `x.Delete(...)` (o erro some sem o `_`); `defer` ou `go` da chamada; e o método
// guardado em variável (`f := x.Delete`, `var f = x.Delete`, `f, g := x.Delete, y`); e o mesmo valor sem nome, que esconde a chamada de quem
// recebe a função (QUAL-35): argumento (`usar(x.Delete)`), `return x.Delete` e campo ou elemento de literal (`T{Remover: x.Delete}`,
// `[]func(...){x.Delete}`). Passam `err := x.Delete(...)`, `if err := ...; err != nil` e `return x.Delete(...)` (chamada, não valor).
func deleteIgnorado(f Fonte) []string {
	var achados []string
	achar := func(pos token.Pos, como string) {
		if !Liberada(f, pos, "storage:ok") {
			achados = append(achados, Achado(f, pos, "o erro de Delete do armazenamento foi jogado fora ("+como+"): use storage.Remover (depois do commit) ou escreva `//storage:ok motivo` (ROB-66, QUAL-33)"))
		}
	}
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 1 && len(n.Rhs) == 1 {
				if id, ok := n.Lhs[0].(*ast.Ident); ok && id.Name == "_" {
					if _, ok := chamaDelete(n.Rhs[0]); ok {
						achar(n.Pos(), "`_ =`")
					}
					return true
				}
			}
			for _, r := range n.Rhs {
				if metodoDelete(r) {
					achar(n.Pos(), "método guardado em variável")
				}
			}
		case *ast.ValueSpec:
			for _, v := range n.Values {
				if metodoDelete(v) {
					achar(n.Pos(), "método guardado em variável")
				}
			}
		case *ast.CallExpr:
			for _, a := range n.Args {
				if metodoDelete(a) {
					achar(a.Pos(), "método passado como argumento")
				}
			}
		case *ast.ReturnStmt:
			for _, r := range n.Results {
				if metodoDelete(r) {
					achar(r.Pos(), "método devolvido sem chamar")
				}
			}
		case *ast.KeyValueExpr:
			if metodoDelete(n.Value) {
				achar(n.Value.Pos(), "método guardado em campo de literal")
			}
		case *ast.CompositeLit:
			for _, e := range n.Elts {
				if metodoDelete(e) {
					achar(e.Pos(), "método guardado em elemento de literal")
				}
			}
		case *ast.ExprStmt:
			if _, ok := chamaDelete(n.X); ok {
				achar(n.Pos(), "chamada solta, sem olhar o erro")
			}
		case *ast.DeferStmt:
			if _, ok := chamaDelete(n.Call); ok {
				achar(n.Pos(), "dentro de `defer`")
			}
		case *ast.GoStmt:
			if _, ok := chamaDelete(n.Call); ok {
				achar(n.Pos(), "dentro de `go`")
			}
		}
		return true
	})
	return achados
}

func TestGuardaDeleteIgnoradoReconheceOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"st.Delete ignorado", "package x\nfunc f(st S) {\n\t_ = st.Delete(ctx, k)\n}\n", 1},
		{"s.arquivos.Delete ignorado", "package x\nfunc f(s S) {\n\t_ = s.arquivos.Delete(ctx, k)\n}\n", 1},
		{"s.st.Delete ignorado dentro de laço", "package x\nfunc f(s S) {\n\tfor _, k := range ks {\n\t\t_ = s.st.Delete(ctx, k)\n\t}\n}\n", 1},
		{"storage.Remover passa", "package x\nfunc f(st S) {\n\tstorage.Remover(ctx, st, k, \"a.b\")\n}\n", 0},
		{"erro tratado", "package x\nfunc f(st S) error {\n\treturn st.Delete(ctx, k)\n}\n", 0},
		{"erro guardado", "package x\nfunc f(st S) {\n\terr := st.Delete(ctx, k)\n\t_ = err\n}\n", 0},
		{"liberado com motivo (linha de cima)", "package x\nfunc f(st S) {\n\t//storage:ok arquivo temporário do teste\n\t_ = st.Delete(ctx, k)\n}\n", 0},
		{"liberado com motivo (mesma linha)", "package x\nfunc f(st S) {\n\t_ = st.Delete(ctx, k) //storage:ok arquivo temporário do teste\n}\n", 0},
		{"liberado sem motivo", "package x\nfunc f(st S) {\n\t//storage:ok\n\t_ = st.Delete(ctx, k)\n}\n", 1},
		{"outro método", "package x\nfunc f(st S) {\n\t_ = st.Remove(ctx, k)\n}\n", 0},
		{"Delete sem contexto (map, etc.)", "package x\nfunc f(m M) {\n\t_ = m.Delete(k)\n}\n", 0},
		{"só em comentário ou texto", "package x\n// _ = st.Delete(ctx, k)\nvar s = \"_ = st.Delete(ctx, k)\"\n", 0},
		{"chamada solta", "package x\nfunc f(st S) {\n\tst.Delete(ctx, k)\n}\n", 1},
		{"chamada solta liberada", "package x\nfunc f(st S) {\n\t//storage:ok arquivo temporário do teste\n\tst.Delete(ctx, k)\n}\n", 0},
		{"defer", "package x\nfunc f(st S) {\n\tdefer st.Delete(ctx, k)\n}\n", 1},
		{"defer liberado", "package x\nfunc f(st S) {\n\tdefer st.Delete(ctx, k) //storage:ok arquivo temporário do teste\n}\n", 0},
		{"go", "package x\nfunc f(st S) {\n\tgo st.Delete(ctx, k)\n}\n", 1},
		{"go liberado", "package x\nfunc f(st S) {\n\t//storage:ok arquivo temporário do teste\n\tgo st.Delete(ctx, k)\n}\n", 0},
		{"método guardado", "package x\nfunc f(st S) {\n\tg := st.Delete\n\tg(ctx, k)\n}\n", 1},
		{"método guardado com var", "package x\nvar g = st.Delete\n", 1},
		{"método guardado liberado", "package x\nfunc f(st S) {\n\t//storage:ok arquivo temporário do teste\n\tg := st.Delete\n\tg(ctx, k)\n}\n", 0},
		{"err := passa", "package x\nfunc f(st S) error {\n\terr := st.Delete(ctx, k)\n\treturn err\n}\n", 0},
		{"if err := passa", "package x\nfunc f(st S) error {\n\tif err := st.Delete(ctx, k); err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n", 0},
		{"Delete de um argumento solto", "package x\nfunc f(m M) {\n\tm.Delete(k)\n\tdefer m.Delete(k)\n\tgo m.Delete(k)\n}\n", 0},
		{"método como argumento", "package x\nfunc f(st S) {\n\tusar(st.Delete)\n}\n", 1},
		{"método como argumento liberado", "package x\nfunc f(st S) {\n\t//storage:ok limpeza do teste\n\tusar(st.Delete)\n}\n", 0},
		{"método devolvido", "package x\nfunc f(st S) func(context.Context, string) error {\n\treturn st.Delete\n}\n", 1},
		{"método devolvido liberado", "package x\nfunc f(st S) func(context.Context, string) error {\n\treturn st.Delete //storage:ok adaptador do teste\n}\n", 0},
		{"método em campo de literal", "package x\nvar l = T{Remover: st.Delete}\n", 1},
		{"método em campo de literal liberado", "package x\nvar l = T{\n\t//storage:ok adaptador do teste\n\tRemover: st.Delete,\n}\n", 0},
		{"método em elemento de literal", "package x\nvar l = []func(context.Context, string) error{st.Delete}\n", 1},
		{"método em elemento de literal liberado", "package x\nvar l = []func(context.Context, string) error{\n\t//storage:ok adaptador do teste\n\tst.Delete,\n}\n", 0},
		{"método em atribuição múltipla", "package x\nfunc f(st S) {\n\ta, b := st.Delete, st.Put\n\t_, _ = a, b\n}\n", 1},
		{"Remover como argumento passa", "package x\nfunc f(st S) {\n\tusar(st.Remover)\n}\n", 0},
		{"Delete chamado como argumento passa", "package x\nfunc f(st S) {\n\tusar(st.Delete(ctx, k))\n}\n", 0},
		{"defer de closure que ignora", "package x\nfunc f(st S) {\n\tdefer func() { st.Delete(ctx, k) }()\n}\n", 1},
		{"dentro de closure", "package x\nfunc f(st S) {\n\tgo func() {\n\t\t_ = st.Delete(ctx, k)\n\t}()\n}\n", 1},
	}
	for _, c := range casos {
		if got := deleteIgnorado(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestArquiteturaNinguemIgnoraOErroDeDeleteDoArmazenamento percorre api/internal (menos testes e a própria platform/storage). Sem teto:
// os 8 pontos de hoje viraram storage.Remover (ROB-66) e o número só pode ficar em zero.
func TestArquiteturaNinguemIgnoraOErroDeDeleteDoArmazenamento(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		if strings.HasPrefix(f.Rel, "platform/storage/") {
			continue
		}
		for _, m := range deleteIgnorado(f) {
			t.Error(m)
		}
	}
}
