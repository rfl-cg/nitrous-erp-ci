package arqtest

import (
	"go/ast"
	"maps"
	"path/filepath"
	"strconv"
	"testing"
)

// marcadorOrdem libera, com motivo, um `range` sobre `map` cujo corpo a guarda enxerga mas em que a ordem não importa.
const marcadorOrdem = "//ordem:ok"

// chamadasComOrdem são os métodos cuja ordem de chamada vira o texto do SQL, os `$n` ou a ordem das linhas gravadas.
var chamadasComOrdem = map[string]bool{"Exec": true, "Query": true, "QueryRow": true, "Param": true, "AddArgs": true, "Add": true}

// mapaSemOrdem devolve «arquivo:linha: msg» para cada `for … range` sobre um `map` (literal, ou variável que o arquivo declara como
// `map`) cujo corpo importa a ordem (ROB-78). Em Go a ordem desse laço é sorteada a cada execução, então um corpo que:
//
//	(a) chama Exec, Query ou QueryRow (grava ou lê em ordem sorteada: duas transações em ordem contrária travam o banco),
//	(b) monta SQL (Param, AddArgs ou Add de db.Condicoes, ou a função `add` que a lista recebe): a ordem das condições e dos `$n` muda
//	    a cada chamada, e com ela o texto do SQL e o plano preparado,
//	(c) tem `return` com erro: a pessoa vê o erro de um campo ou de outro, conforme o sorteio,
//
// precisa percorrer uma lista com ordem fixa (`[]struct{…}`, ou slices.Sorted(maps.Keys(m)) quando o mapa vem de fora).
// `//ordem:ok motivo` na linha ou na de cima libera (marcador sem motivo não vale, e marcador sem uso é achado). O `f.Add` do
// apperr.Fields não conta: grava noutro `map`.
//
// Limites (sem tipos): «variável de tipo map» é o nome que o próprio arquivo declara como `map` (`x := map…{}`, `make(map…)`, `var x map…`,
// parâmetro ou resultado, só dentro da função onde é declarado; campo de struct do próprio arquivo, em qualquer função); `Add` só conta quando o receptor é um db.Condicoes pelo mesmo critério. Um `range` sobre o
// resultado de uma chamada que devolve `map` não é visto.
func mapaSemOrdem(f Fonte) []string {
	var out []string
	conds := nomesDeCondicoes(f)
	usados := map[int]bool{} // linha do marcador → liberou algo
	linhasMarcador := LinhasMarcadas(f.Fset, f.Arquivo, marcadorOrdem)
	_, campos := nomesDeMapa(f.Arquivo)
	globais := map[string]bool{}
	for _, d := range f.Arquivo.Decls {
		if g, ok := d.(*ast.GenDecl); ok {
			ids, _ := nomesDeMapa(g)
			maps.Copy(globais, ids)
		}
	}
	for _, d := range f.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		locais, _ := nomesDeMapa(fn) // o nome vale só dentro da função onde é declarado como `map`
		maps.Copy(locais, globais)
		ast.Inspect(fn, func(n ast.Node) bool {
			r, ok := n.(*ast.RangeStmt)
			if !ok || !ehMapa(r.X, locais, campos) {
				return true
			}
			msg := ""
			switch {
			case corpoChama(r.Body, chamaBanco):
				msg = "grava ou lê no banco"
			case corpoChama(r.Body, func(c *ast.CallExpr) bool { return montaSQL(c, conds) }):
				msg = "monta SQL"
			case corpoRetornaErro(r.Body):
				msg = "devolve o primeiro erro"
			default:
				return true
			}
			l := f.Fset.Position(r.Pos()).Line
			switch {
			case linhasMarcador[l]:
				usados[l] = true
			case linhasMarcador[l-1]:
				usados[l-1] = true
			default:
				out = append(out, Achado(f, r.Pos(), "`range` sobre `map` que "+msg+": a ordem é sorteada a cada chamada (ROB-78); percorra uma lista com ordem fixa ou slices.Sorted(maps.Keys(m)), ou escreva `"+marcadorOrdem+" motivo`"))
			}
			return true
		})
	}
	for _, p := range SemMotivo(f.Fset, f.Arquivo, marcadorOrdem) {
		out = append(out, Achado(f, p, "`"+marcadorOrdem+"` sem motivo"))
	}
	for l := range linhasMarcador {
		if !usados[l] {
			out = append(out, f.Rel+":"+strconv.Itoa(l)+": `"+marcadorOrdem+"` sem uso: nenhum `range` sobre `map` com efeito nesta linha nem na de baixo (apague o marcador)")
		}
	}
	return out
}

// ehMapa: o literal `map[K]V{…}`, `make(map…)` ou o nome (ou seletor) que o arquivo declara como `map`.
func ehMapa(e ast.Expr, locais, campos map[string]bool) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		_, ok := x.Type.(*ast.MapType)
		return ok
	case *ast.Ident:
		return locais[x.Name]
	case *ast.SelectorExpr:
		return campos[x.Sel.Name]
	}
	return false
}

// nomesDeMapa reúne, sob root, os nomes de variável, parâmetro e resultado declarados com tipo `map` (nomes) e os campos de struct
// com tipo `map` (campos).
func nomesDeMapa(root ast.Node) (nomes, campos map[string]bool) {
	nomes, campos = map[string]bool{}, map[string]bool{}
	ehTipoMapa := func(e ast.Expr) bool {
		if s, ok := e.(*ast.StarExpr); ok {
			e = s.X
		}
		_, ok := e.(*ast.MapType)
		return ok
	}
	ehValorMapa := func(e ast.Expr) bool {
		switch x := ast.Unparen(e).(type) {
		case *ast.CompositeLit:
			return ehTipoMapa(x.Type)
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "make" && len(x.Args) > 0 {
				return ehTipoMapa(x.Args[0])
			}
		}
		return false
	}
	declara := func(l *ast.FieldList, alvo map[string]bool) {
		if l == nil {
			return
		}
		for _, fd := range l.List {
			if ehTipoMapa(fd.Type) {
				for _, nm := range fd.Names {
					alvo[nm.Name] = true
				}
			}
		}
	}
	ast.Inspect(root, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncType:
			declara(x.Params, nomes)
			declara(x.Results, nomes)
		case *ast.StructType:
			declara(x.Fields, campos)
		case *ast.ValueSpec:
			if x.Type != nil && ehTipoMapa(x.Type) {
				for _, nm := range x.Names {
					nomes[nm.Name] = true
				}
			}
			for i, v := range x.Values {
				if i < len(x.Names) && ehValorMapa(v) {
					nomes[x.Names[i].Name] = true
				}
			}
		case *ast.AssignStmt:
			for i, l := range x.Lhs {
				if id, ok := l.(*ast.Ident); ok && i < len(x.Rhs) && ehValorMapa(x.Rhs[i]) {
					nomes[id.Name] = true
				}
			}
		}
		return true
	})
	return nomes, campos
}

// nomesDeCondicoes reúne os nomes que o arquivo declara como db.Condicoes (`x := db.NovasCondicoes(…)`, `*db.Condicoes`, `.ComArgs`).
func nomesDeCondicoes(f Fonte) map[string]bool {
	nomes := map[string]bool{}
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Field:
			if t := nomeDoTipo(x.Type); t == "Condicoes" {
				for _, nm := range x.Names {
					nomes[nm.Name] = true
				}
			}
		case *ast.AssignStmt:
			for i, l := range x.Lhs {
				id, ok := l.(*ast.Ident)
				if !ok || i >= len(x.Rhs) {
					continue
				}
				if c, ok := ast.Unparen(x.Rhs[i]).(*ast.CallExpr); ok && terminaEm(c.Fun, "NovasCondicoes", "ComArgs") {
					nomes[id.Name] = true
				}
			}
		}
		return true
	})
	return nomes
}

// nomeDoTipo devolve o último nome de um tipo (`*db.Condicoes` → «Condicoes»).
func nomeDoTipo(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return nomeDoTipo(x.X)
	case *ast.SelectorExpr:
		return x.Sel.Name
	case *ast.Ident:
		return x.Name
	}
	return ""
}

// terminaEm diz se a função chamada é `pkg.Nome`, `x.Nome` ou `Nome` com um dos nomes dados.
func terminaEm(fun ast.Expr, nomes ...string) bool {
	var nome string
	switch x := fun.(type) {
	case *ast.SelectorExpr:
		nome = x.Sel.Name
	case *ast.Ident:
		nome = x.Name
	}
	for _, n := range nomes {
		if nome == n {
			return true
		}
	}
	return false
}

// corpoChama diz se o corpo tem uma chamada que satisfaz quer (sem entrar em função literal: ela roda quando alguém a chamar).
func corpoChama(corpo *ast.BlockStmt, quer func(*ast.CallExpr) bool) bool {
	achou := false
	ast.Inspect(corpo, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if c, ok := n.(*ast.CallExpr); ok && quer(c) {
			achou = true
		}
		return !achou
	})
	return achou
}

// chamaBanco: `x.Exec(…)`, `x.Query(…)` ou `x.QueryRow(…)`.
func chamaBanco(c *ast.CallExpr) bool {
	s, ok := c.Fun.(*ast.SelectorExpr)
	return ok && (s.Sel.Name == "Exec" || s.Sel.Name == "Query" || s.Sel.Name == "QueryRow")
}

// montaSQL: Param/AddArgs/Add num db.Condicoes, ou a chamada da função `add` que o chamador passa para montar as condições.
func montaSQL(c *ast.CallExpr, conds map[string]bool) bool {
	switch x := c.Fun.(type) {
	case *ast.Ident:
		return x.Name == "add"
	case *ast.SelectorExpr:
		if !chamadasComOrdem[x.Sel.Name] {
			return false
		}
		if x.Sel.Name == "Param" || x.Sel.Name == "AddArgs" {
			return true
		}
		if r, ok := ast.Unparen(x.X).(*ast.Ident); ok {
			return conds[r.Name]
		}
	}
	return false
}

// corpoRetornaErro diz se o corpo tem um `return` (fora de função literal) cujo último resultado é um erro: `err`, ou uma chamada de
// apperr, errors ou fmt (`apperr.Invalid(…)`, `fmt.Errorf(…)`).
func corpoRetornaErro(corpo *ast.BlockStmt) bool {
	achou := false
	ast.Inspect(corpo, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		r, ok := n.(*ast.ReturnStmt)
		if !ok || len(r.Results) == 0 {
			return !achou
		}
		switch u := ast.Unparen(r.Results[len(r.Results)-1]).(type) {
		case *ast.Ident:
			achou = u.Name == "err"
		case *ast.CallExpr:
			if s, ok := u.Fun.(*ast.SelectorExpr); ok {
				if p, ok := s.X.(*ast.Ident); ok {
					achou = p.Name == "apperr" || p.Name == "errors" || p.Name == "fmt"
				}
			}
		}
		return !achou
	})
	return achou
}

// mapaOrdemTeto é o que a guarda enxerga e ainda não foi convertido: contagem exata por arquivo, com o motivo. Um ponto a mais reprova
// (código novo usa lista com ordem fixa), um a menos também (apague a linha daqui). Os três «só lê» são inócuos; os demais são a 2.ª fatia do ROB-78.
var mapaOrdemTeto = map[string]Excecao{
	"estoque/estoque.go": {1, "só lê o último número de cada tipo de numeração (leitura consistente): o erro é o do banco, qualquer que seja a ordem"},
	"rotas/rotas.go":     {1, "só lê dois SELECT DISTINCT (bairros e cidades) para listas de filtro: o erro é o do banco, qualquer que seja a ordem"},
	"vendas/vendas.go":   {1, "só lê numeracao.Ultimo de cada tipo (leitura consistente): o erro é o do banco, qualquer que seja a ordem"},
}

// TestArquiteturaMapaComOrdemFixa percorre api/internal (menos os testes).
func TestArquiteturaMapaComOrdemFixa(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		for _, m := range mapaSemOrdem(f) {
			achou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], m)
		}
	}
	for _, rel := range ConfereExcecoes(t, achou, mapaOrdemTeto) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

func TestGuardaMapaOrdemReconheceOsCasosPlantados(t *testing.T) {
	casos := []struct {
		nome, corpo string
		achados     int
	}{
		{"literal com tx.Exec", `for k, v := range map[string]string{"a": x, "b": y} { tx.Exec(ctx, "INSERT", k, v) }`, 1},
		{"literal com tx.Query", `for k := range map[string]int{"a": 1} { tx.Query(ctx, "SELECT", k) }`, 1},
		{"literal com QueryRow", `for k := range map[string]int{"a": 1} { tx.QueryRow(ctx, "SELECT", k).Scan(&n) }`, 1},
		{"variável map com Exec", "novos := map[string]string{}\nfor k, v := range novos { tx.Exec(ctx, \"INSERT\", k, v) }", 1},
		{"variável make(map) com Exec", "m := make(map[string]int)\nfor k := range m { tx.Exec(ctx, \"x\", k) }", 1},
		{"variável var com Exec", "var m map[string]int\nfor k := range m { tx.Exec(ctx, \"x\", k) }", 1},
		{"Add de db.Condicoes", "c := db.NovasCondicoes(\"true\")\nfor col, v := range map[string]string{\"a\": x} { c.Add(col+\" = ?\", v) }", 1},
		{"Add de db.Condicoes (ComArgs)", "c := db.NovasCondicoes(\"true\").ComArgs(1)\nfor col, v := range map[string]string{\"a\": x} { c.Add(col+\" = ?\", v) }", 1},
		{"Param", "for k := range map[string]int{\"a\": 1} { _ = c.Param(k) }", 1},
		{"AddArgs", "for k := range map[string]int{\"a\": 1} { c.AddArgs(\"x = ?\", k) }", 1},
		{"a função add que a lista recebe", `for col, v := range map[string]string{"a": x} { add(col+" = ?", v) }`, 1},
		{"return com err", `for k := range map[string]int{"a": 1} { if err := f(k); err != nil { return err } }`, 1},
		{"return com apperr", `for k := range map[string]int{"a": 1} { return apperr.Invalid(k) }`, 1},
		{"return com valor e erro", `for k := range map[string]int{"a": 1} { return p, fmt.Errorf("x %s", k) }`, 1},
		{"só soma: não acha", `for _, v := range map[string]int{"a": 1} { total += v }`, 0},
		{"f.Add do apperr.Fields não conta", `for k, v := range map[string]string{"a": x} { f.Add(k, v) }`, 0},
		{"return sem erro não conta", `for k := range map[string]int{"a": 1} { if k == "a" { return true } }`, 0},
		{"return nil não conta", `for k := range map[string]int{"a": 1} { _ = k; return nil }`, 0},
		{"range sobre fatia com Exec", `for _, c := range []struct{ k string }{{"a"}} { tx.Exec(ctx, "x", c.k) }`, 0},
		{"range sobre variável que não é map", "ids := []string{}\nfor _, id := range ids { tx.Exec(ctx, \"x\", id) }", 0},
		{"Exec dentro de função literal não conta", `for k := range map[string]int{"a": 1} { fn := func() { tx.Exec(ctx, "x", k) }; _ = fn }`, 0},
		{"comentário não conta", "// for k := range map[string]int{} { tx.Exec(ctx, k) }\n_ = 1", 0},
		{"liberado com motivo (linha de cima)", "//ordem:ok só lê o último número de cada tipo\nfor k := range map[string]int{\"a\": 1} { tx.Query(ctx, \"x\", k) }", 0},
		{"liberado com motivo (mesma linha)", `for k := range map[string]int{"a": 1} { tx.Query(ctx, "x", k) } //ordem:ok lê duas consultas sem efeito`, 0},
		{"marcador sem motivo não vale (e é achado)", "//ordem:ok\nfor k := range map[string]int{\"a\": 1} { tx.Query(ctx, \"x\", k) }", 2},
		{"marcador sem uso é achado", "//ordem:ok motivo qualquer\nx := 1\n_ = x", 1},
	}
	for _, c := range casos {
		src := "package p\nfunc f() {\n" + c.corpo + "\n}\n"
		if got := mapaSemOrdem(Plantada(t, "x.go", src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}
