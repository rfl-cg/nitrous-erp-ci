package arqtest

import (
	"go/ast"
	"go/types"
	"path/filepath"
	"testing"
)

// ctxCancelavel devolve «arquivo:linha: msg» para cada uso do contexto cancelável X dentro da função de uma transação aberta com
// `context.WithoutCancel(X)` (direto no primeiro argumento de `.Tx(`, `.TxRegistrando(` ou `.SysTx(`, ou por um identificador definido por
// `ident := context.WithoutCancel(X)` na mesma função) que não está liberado por `//ctx:ok motivo` (ROB-76). A transação sem cancelamento existe
// para a gravação sobreviver ao cliente que desconectou; um `tx.Exec(ctx, …)` ou `audit.Log(ctx, …)` lá dentro cancela junto com o cliente e
// desfaz o que a transação protegia (a nota ficava rascunho sem o motivo; o resumo era enviado de novo). Dentro da função, use o contexto da
// transação (`bg`). Só vale como argumento de chamada; `context.WithoutCancel(X)` dentro da função não conta.
func ctxCancelavel(f Fonte) []string {
	var achados []string
	for _, d := range f.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		// ident := context.WithoutCancel(X), na função inteira.
		semCancelar := map[string]string{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			a, ok := n.(*ast.AssignStmt)
			if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
				return true
			}
			id, ok := a.Lhs[0].(*ast.Ident)
			// `ctx = context.WithoutCancel(ctx)` troca o próprio contexto: dali em diante ele não cancela, nada a vigiar.
			if x, ehWC := semCancelarDe(a.Rhs[0]); ok && ehWC && id.Name != x {
				semCancelar[id.Name] = x
			}
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) == 0 {
				return true
			}
			sel, ok := c.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Tx" && sel.Sel.Name != "TxRegistrando" && sel.Sel.Name != "SysTx") {
				return true
			}
			// O contexto da transação é o primeiro argumento (na TxRegistrando e na SysTx também).
			x, sem := semCancelarDe(c.Args[0])
			if !sem {
				if id, ok := c.Args[0].(*ast.Ident); ok {
					x, sem = semCancelar[id.Name]
				}
			}
			if !sem {
				return true
			}
			for _, arg := range c.Args[1:] {
				lit, ok := arg.(*ast.FuncLit)
				if !ok {
					continue
				}
				achados = append(achados, usosDe(f, lit.Body, x)...)
			}
			return true
		})
	}
	return achados
}

// semCancelarDe diz se e é `context.WithoutCancel(X)` e devolve X como texto.
func semCancelarDe(e ast.Expr) (string, bool) {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 1 {
		return "", false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "WithoutCancel" {
		return "", false
	}
	if p, ok := sel.X.(*ast.Ident); !ok || p.Name != "context" {
		return "", false
	}
	return types.ExprString(c.Args[0]), true
}

// usosDe acha, em corpo, as chamadas que recebem X como argumento (fora de um `context.WithoutCancel(X)`), sem entrar numa função
// aninhada que redeclara X como parâmetro (outro contexto, de outra função).
func usosDe(f Fonte, corpo *ast.BlockStmt, x string) []string {
	var achados []string
	ast.Inspect(corpo, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncLit:
			for _, p := range v.Type.Params.List {
				for _, nome := range p.Names {
					if nome.Name == x {
						return false
					}
				}
			}
		case *ast.CallExpr:
			if _, wc := semCancelarDe(v); wc {
				return false
			}
			for _, a := range v.Args {
				if types.ExprString(a) == x && !Liberada(f, a.Pos(), "ctx:ok") {
					achados = append(achados, Achado(f, a.Pos(), "`"+x+"` (cancelável) usado dentro de uma transação aberta com context.WithoutCancel("+x+"): use o contexto da transação ou escreva `//ctx:ok motivo` (ROB-76)"))
				}
			}
		}
		return true
	})
	return achados
}

func TestGuardaCtxCancelavelReconheceOCasoPlantado(t *testing.T) {
	const cab = "package x\nfunc f(s S, ctx C) error {\n"
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"tx.Exec(ctx", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\t_, e := tx.Exec(ctx, q)\n\t\treturn e\n\t})\n}\n", 1},
		{"audit.Log(ctx", cab + "\treturn s.db.TxRegistrando(context.WithoutCancel(ctx), \"a.b\", func(tx T) error {\n\t\treturn audit.Log(ctx, tx, \"x\")\n\t})\n}\n", 1},
		{"SysTx também", cab + "\treturn s.db.SysTx(context.WithoutCancel(ctx), func(tx T) error {\n\t\treturn audit.Log(ctx, tx, \"x\")\n\t})\n}\n", 1},
		{"identificador bg := WithoutCancel", cab + "\tbg := context.WithoutCancel(ctx)\n\treturn s.db.Tx(bg, func(tx T) error {\n\t\t_, e := tx.Exec(ctx, q)\n\t\treturn e\n\t})\n}\n", 1},
		{"dois usos, dois achados", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\t_, e := tx.Exec(ctx, q)\n\t\treturn audit.Log(ctx, tx, \"x\", e)\n\t})\n}\n", 2},
		{"usa o bg dentro", cab + "\tbg := context.WithoutCancel(ctx)\n\treturn s.db.Tx(bg, func(tx T) error {\n\t\t_, e := tx.Exec(bg, q)\n\t\treturn audit.Log(bg, tx, \"x\", e)\n\t})\n}\n", 0},
		{"WithoutCancel(ctx) dentro não conta", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\treturn audit.Log(context.WithoutCancel(ctx), tx, \"x\")\n\t})\n}\n", 0},
		{"ctx = WithoutCancel(ctx) troca o próprio contexto", cab + "\tctx = context.WithoutCancel(ctx)\n\treturn s.db.Tx(ctx, func(tx T) error {\n\t\t_, e := tx.Exec(ctx, q)\n\t\treturn e\n\t})\n}\n", 0},
		{"ctx de outra função aninhada", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\treturn corre(func(ctx C) error { return g(ctx) })\n\t})\n}\n", 0},
		{"transação com o ctx cancelável não é o caso", cab + "\treturn s.db.Tx(ctx, func(tx T) error {\n\t\t_, e := tx.Exec(ctx, q)\n\t\treturn e\n\t})\n}\n", 0},
		{"ctx de outra função, fora da transação", cab + "\tbg := context.WithoutCancel(ctx)\n\t_ = g(ctx)\n\treturn s.db.Tx(bg, func(tx T) error { return nil })\n}\n", 0},
		{"bg definido em outra função", "package x\nfunc a(ctx C) { bg := context.WithoutCancel(ctx); _ = bg }\nfunc b(s S, ctx C) error {\n\treturn s.db.Tx(bg, func(tx T) error {\n\t\t_, e := tx.Exec(ctx, q)\n\t\treturn e\n\t})\n}\n", 0},
		{"liberado com motivo (mesma linha)", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\t_, e := tx.Exec(ctx, q) //ctx:ok a consulta é do cliente\n\t\treturn e\n\t})\n}\n", 0},
		{"liberado com motivo (linha de cima)", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\t//ctx:ok a consulta é do cliente\n\t\t_, e := tx.Exec(ctx, q)\n\t\treturn e\n\t})\n}\n", 0},
		{"liberado sem motivo", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\t//ctx:ok\n\t\t_, e := tx.Exec(ctx, q)\n\t\treturn e\n\t})\n}\n", 1},
		{"só em comentário ou texto", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\t// tx.Exec(ctx, q)\n\t\t_ = \"tx.Exec(ctx, q)\"\n\t\treturn nil\n\t})\n}\n", 0},
		{"ctx.Done não é argumento", cab + "\treturn s.db.Tx(context.WithoutCancel(ctx), func(tx T) error {\n\t\t<-ctx.Done()\n\t\treturn nil\n\t})\n}\n", 0},
	}
	for _, c := range casos {
		if got := ctxCancelavel(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// ctxCancelavelTeto é o teto por arquivo dos usos do contexto cancelável dentro de transação sem cancelamento. Nasce zerado (ROB-76: os 4 pontos
// do fiscal/notas e do iaresumo saíram junto); um uso novo reprova até usar o contexto da transação ou ganhar `//ctx:ok motivo`.
var ctxCancelavelTeto = map[string]Excecao{}

// TestArquiteturaTransacaoSemCancelamentoNaoUsaOCtxCancelavel percorre api/internal (menos testes e arquivos `*fake*`).
func TestArquiteturaTransacaoSemCancelamentoNaoUsaOCtxCancelavel(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		for _, a := range ctxCancelavel(f) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], a)
		}
	}
	for _, rel := range ConfereExcecoes(t, achou, ctxCancelavelTeto) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}
