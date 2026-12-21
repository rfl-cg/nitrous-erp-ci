package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// condicoesAMao devolve «arquivo:linha: msg» para cada `X := func(<c> string, <v> any) { … strings.ReplaceAll(<c>, "?", …) … }` de f que não
// está liberado por `//onde:ok motivo` (DUP-196). É o WHERE com parâmetros posicionais escrito à mão (cada `?` vira o `$n` do argumento
// que acabou de entrar); a forma única é db.Condicoes (platform/db/condicoes.go), que a lista do financeiro, os relatórios e o resto usam.
// Quem escreve o laço de novo erra o número do parâmetro quando mistura com um `$%d` à mão, e a lista devolve a linha errada sem erro.
// Não pega o `SET` de um UPDATE (`add := func(col string, v any)` do bancoapi.go): ele não troca `?`.
func condicoesAMao(f Fonte) []string {
	var achados []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			return true
		}
		fn, ok := a.Rhs[0].(*ast.FuncLit)
		if !ok {
			return true
		}
		cond, ok := paramCondicao(fn)
		if !ok || !trocaInterrogacao(fn.Body, cond) {
			return true
		}
		if !Liberada(f, a.Pos(), "onde:ok") {
			achados = append(achados, Achado(f, a.Pos(), "WHERE com `?` trocado por `$n` à mão: use db.NovasCondicoes/db.Condicoes (platform/db/condicoes.go) ou escreva `//onde:ok motivo` (DUP-196)"))
		}
		return true
	})
	return achados
}

// paramCondicao devolve o nome do primeiro parâmetro quando a função é `func(<cond> string, <v> any)`.
func paramCondicao(fn *ast.FuncLit) (string, bool) {
	var nomes []*ast.Ident
	var tipos []string
	for _, p := range fn.Type.Params.List {
		t, ok := p.Type.(*ast.Ident)
		if !ok {
			return "", false
		}
		for _, n := range p.Names {
			nomes = append(nomes, n)
			tipos = append(tipos, t.Name)
		}
	}
	if len(nomes) != 2 || tipos[0] != "string" || tipos[1] != "any" {
		return "", false
	}
	return nomes[0].Name, true
}

// trocaInterrogacao diz se o corpo chama strings.ReplaceAll(<cond>, "?", …).
func trocaInterrogacao(corpo *ast.BlockStmt, cond string) bool {
	achou := false
	ast.Inspect(corpo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || len(c.Args) < 2 {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "ReplaceAll" {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "strings" {
			return true
		}
		if id, ok := c.Args[0].(*ast.Ident); !ok || id.Name != cond {
			return true
		}
		if lit, ok := c.Args[1].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil && s == "?" {
				achou = true
			}
		}
		return true
	})
	return achou
}

func TestGuardaCondicoesReconheceOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"laço do financeiro", "package x\nfunc f() {\n\tadd := func(cond string, v any) {\n\t\targs = append(args, v)\n\t\twhere = append(where, strings.ReplaceAll(cond, \"?\", fmt.Sprintf(\"$%d\", len(args))))\n\t}\n}\n", 1},
		{"outro nome de parâmetro e Itoa", "package x\nfunc f() {\n\tadd := func(c string, v any) {\n\t\tonde = append(onde, strings.ReplaceAll(c, \"?\", \"$\"+strconv.Itoa(len(args))))\n\t}\n}\n", 1},
		{"atribuição simples", "package x\nfunc f() {\n\tvar add func(string, any)\n\tadd = func(cond string, v any) { _ = strings.ReplaceAll(cond, \"?\", \"$1\") }\n}\n", 1},
		{"o SET de um UPDATE não troca ?", "package x\nfunc f() {\n\tadd := func(col string, v any) {\n\t\targs = append(args, v)\n\t\tset = append(set, col+\" = $\"+strconv.Itoa(len(args)))\n\t}\n}\n", 0},
		{"ReplaceAll de outro texto", "package x\nfunc f() {\n\tadd := func(cond string, v any) {\n\t\t_ = strings.ReplaceAll(cond, \"#\", \"$1\")\n\t}\n}\n", 0},
		{"ReplaceAll de outra variável", "package x\nfunc f(sql string) {\n\tadd := func(cond string, v any) {\n\t\t_ = strings.ReplaceAll(sql, \"?\", \"$1\")\n\t}\n}\n", 0},
		{"assinatura diferente", "package x\nfunc f() {\n\tadd := func(cond string) string {\n\t\treturn strings.ReplaceAll(cond, \"?\", \"$1\")\n\t}\n}\n", 0},
		{"só em comentário ou texto", "package x\n// add := func(cond string, v any) { strings.ReplaceAll(cond, \"?\", \"$1\") }\nvar s = \"add := func(cond string, v any) { strings.ReplaceAll(cond, \\\"?\\\", \\\"$1\\\") }\"\n", 0},
		{"liberado com motivo (linha de cima)", "package x\nfunc f() {\n\t//onde:ok monta SQL de outro dialeto\n\tadd := func(cond string, v any) { _ = strings.ReplaceAll(cond, \"?\", \"$1\") }\n}\n", 0},
		{"liberado com motivo (mesma linha)", "package x\nfunc f() {\n\tadd := func(cond string, v any) { _ = strings.ReplaceAll(cond, \"?\", \"$1\") } //onde:ok motivo\n}\n", 0},
		{"liberado sem motivo", "package x\nfunc f() {\n\t//onde:ok\n\tadd := func(cond string, v any) { _ = strings.ReplaceAll(cond, \"?\", \"$1\") }\n}\n", 1},
	}
	for _, c := range casos {
		if got := condicoesAMao(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestArquiteturaCondicoesSoEmDbCondicoes percorre api/internal (menos testes, arquivos `*fake*` e a própria platform/db). Não há teto: o
// DUP-197 levou os 26 laços que sobravam a db.NovasCondicoes, e o laço novo só passa com `//onde:ok motivo` na linha.
func TestArquiteturaCondicoesSoEmDbCondicoes(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		if strings.Contains(filepath.Base(f.Rel), "fake") || strings.HasPrefix(f.Rel, "platform/db/") {
			continue
		}
		for _, m := range condicoesAMao(f) {
			t.Error(m)
		}
	}
}
