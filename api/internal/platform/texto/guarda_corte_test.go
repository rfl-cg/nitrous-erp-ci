package texto

import (
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// TestNinguemCortaTextoPorByte reprova o idioma `if len(x) > N { x = x[:N] }` fora de platform/texto (ROB-33): corte por
// byte pode deixar uma runa UTF-8 pela metade e o Postgres recusa o texto. Quem corta usa texto.LimitarBytes. A exceção é o
// marcador `//texto:ok motivo` na linha de cima ou na mesma linha (texto ASCII por definição), ou cortesPendentes.
func TestNinguemCortaTextoPorByte(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/texto/"}, Comentarios: true})
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, c := range achadosCorteBytes(fontes) {
		achou[c.rel]++
		msgs[c.rel] = append(msgs[c.rel], c.msg)
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, cortesPendentes) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
}

// cortesPendentes lista, com a contagem exata, os cortes por byte de texto livre que ainda não viraram texto.LimitarBytes.
// Está vazia desde o ROB-33b; um corte novo, em qualquer arquivo, reprova. Para liberar uma fatia use `//texto:ok motivo`.
var cortesPendentes = map[string]arqtest.Excecao{}

// cortePendente é um achado da guarda: o arquivo e a mensagem.
type cortePendente struct{ rel, msg string }

// achadosCorteBytes acha `x = x[:N]`, `a.b = a.b[:N]` e `x = strings.TrimSpace(x[:N])` com N literal inteiro ou constante
// nomeada, qualquer que seja o tipo de x, menos os nomes que a função declara como não texto (`[]byte`, `[]T`, resultado de
// strings.Fields, strings.Split etc.) e os liberados por `//texto:ok motivo`. Campo (`a.b`) não tem tipo que a guarda veja,
// então todo corte de campo reprova até ganhar o marcador: se for texto, use texto.LimitarBytes; se for fatia, marque.
// N calculado (`h[:i]`, `s[:len(s)-1]`) fica de fora: costuma vir de uma busca por delimitador ASCII, que não parte runa.
func achadosCorteBytes(fontes []arqtest.Fonte) []cortePendente {
	consts := constantesPorPasta(fontes)
	var erros []cortePendente
	for _, f := range fontes {
		cs := consts[path.Dir(f.Rel)]
		for _, d := range f.Arquivo.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			naoTexto := nomesNaoTexto(fn)
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				a, ok := n.(*ast.AssignStmt)
				if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
					return true
				}
				alvo := ehAlvoCorte(a.Lhs[0])
				if alvo == "" || naoTexto[alvo] || !cortaPrefixoFixo(a.Rhs[0], alvo, cs) || arqtest.Liberada(f, a.Pos(), "//texto:ok ") {
					return true
				}
				msg := arqtest.Achado(f, a.Pos(), alvo+" = "+alvo+"[:N] corta texto por byte e pode partir uma letra acentuada: use texto.LimitarBytes (ROB-33)")
				erros = append(erros, cortePendente{f.Rel, msg})
				return true
			})
		}
	}
	return erros
}

// ehAlvoCorte devolve o texto do alvo de uma atribuição que a guarda examina: um nome (`x`) ou um campo (`a.b`, `a.b.c`).
// Qualquer outra coisa (índice, ponteiro desreferenciado) devolve "" e fica de fora.
func ehAlvoCorte(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		if ehCadeiaDeNomes(v.X) {
			return types.ExprString(v)
		}
	}
	return ""
}

// ehCadeiaDeNomes diz se e é `a` ou `a.b.c`: só nomes e seletores, sem chamada nem índice.
func ehCadeiaDeNomes(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return ehCadeiaDeNomes(v.X)
	}
	return false
}

// cortaPrefixoFixo diz se e é `x[:N]` (x é o alvo, nome ou campo) ou `strings.TrimSpace(x[:N])`, com N literal inteiro ou
// constante nomeada.
func cortaPrefixoFixo(e ast.Expr, x string, consts map[string]bool) bool {
	if c, ok := e.(*ast.CallExpr); ok && len(c.Args) == 1 && arqtest.EhSeletor(c.Fun, "strings", "TrimSpace") {
		e = c.Args[0]
	}
	s, ok := e.(*ast.SliceExpr)
	if !ok || s.Low != nil || s.High == nil || s.Slice3 {
		return false
	}
	if !ehCadeiaDeNomes(s.X) || types.ExprString(s.X) != x {
		return false
	}
	switch h := s.High.(type) {
	case *ast.BasicLit:
		return h.Kind == token.INT
	case *ast.Ident:
		return consts[h.Name]
	}
	return false
}

// constantesPorPasta junta os nomes de constante declarados em cada pasta (pacote), no topo ou dentro de função.
func constantesPorPasta(fontes []arqtest.Fonte) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, f := range fontes {
		dir := path.Dir(f.Rel)
		if out[dir] == nil {
			out[dir] = map[string]bool{}
		}
		ast.Inspect(f.Arquivo, func(n ast.Node) bool {
			if g, ok := n.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, sp := range g.Specs {
					for _, nm := range sp.(*ast.ValueSpec).Names {
						out[dir][nm.Name] = true
					}
				}
			}
			return true
		})
	}
	return out
}

// nomesNaoTexto junta os nomes que a função declara como fatia (não texto): parâmetro ou var `[]T`/`[N]T`/`...T`, e `:=`/`=`
// com fatia literal, conversão `[]byte(...)`, make/append, resultado de função que devolve fatia (strings.Fields, Split...) ou
// outro nome já marcado (`cab := b`).
// Heurística por nome dentro da função (sem tipos): o que ela não reconhece é tratado como texto.
func nomesNaoTexto(f ast.Node) map[string]bool {
	nomes := map[string]bool{}
	marca := func(ids []*ast.Ident) {
		for _, nm := range ids {
			nomes[nm.Name] = true
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.Field:
			if ehTipoFatia(v.Type) {
				marca(v.Names)
			}
		case *ast.ValueSpec:
			if ehTipoFatia(v.Type) || (len(v.Values) == 1 && ehFatia(v.Values[0])) {
				marca(v.Names)
			}
		case *ast.AssignStmt:
			if len(v.Lhs) == 1 && len(v.Rhs) == 1 && (ehFatia(v.Rhs[0]) || ehNome(v.Rhs[0], nomes)) {
				if x, ok := v.Lhs[0].(*ast.Ident); ok {
					nomes[x.Name] = true
				}
			}
		}
		return true
	})
	return nomes
}

func ehNome(e ast.Expr, nomes map[string]bool) bool {
	id, ok := e.(*ast.Ident)
	return ok && nomes[id.Name]
}

func ehTipoFatia(e ast.Expr) bool {
	switch e.(type) {
	case *ast.ArrayType, *ast.Ellipsis:
		return true
	}
	return false
}

// fatiasDeTexto são as funções da biblioteca padrão que recebem texto e devolvem fatia.
var fatiasDeTexto = map[string]map[string]bool{
	"strings": {"Fields": true, "FieldsFunc": true, "Split": true, "SplitN": true, "SplitAfter": true, "SplitAfterN": true},
	"bytes":   {"Fields": true, "FieldsFunc": true, "Split": true, "SplitN": true, "SplitAfter": true, "SplitAfterN": true, "TrimSpace": true, "Trim": true, "TrimRight": true, "TrimLeft": true},
}

// metodosDeFatia são métodos comuns que devolvem fatia (regexp, bytes.Buffer).
var metodosDeFatia = map[string]bool{"FindAllString": true, "FindStringSubmatch": true, "FindAllStringSubmatch": true, "Bytes": true}

func ehFatia(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.CompositeLit:
		return ehTipoFatia(v.Type)
	case *ast.CallExpr:
		if ehTipoFatia(v.Fun) {
			return true // conversão []byte(s)
		}
		switch fn := v.Fun.(type) {
		case *ast.Ident:
			return fn.Name == "append" || (fn.Name == "make" && len(v.Args) > 0 && ehTipoFatia(v.Args[0]))
		case *ast.SelectorExpr:
			if p, ok := fn.X.(*ast.Ident); ok && fatiasDeTexto[p.Name][fn.Sel.Name] {
				return true
			}
			return metodosDeFatia[fn.Sel.Name]
		}
	}
	return false
}

// TestGuardaDoCortePegaCasos prova que a guarda funciona: um fonte plantado com corte em texto é reprovado; o mesmo corte
// com marcador e motivo, em fatia, com N calculado ou com LimitarBytes passa.
func TestGuardaDoCortePegaCasos(t *testing.T) {
	casos := []struct {
		nome, src string
		quer      int
	}{
		{"parâmetro string com N literal", "package p\nfunc f(s string) string {\n\ts = s[:15]\n\treturn s\n}\n", 1},
		{"variável local com N literal", "package p\nfunc f() string {\n\tmsg := \"abc\"\n\tif len(msg) > 200 {\n\t\tmsg = msg[:200]\n\t}\n\treturn msg\n}\n", 1},
		{"texto vindo de chamada desconhecida", "package p\nfunc f(x int) string {\n\tmsg := pkg.F(x)\n\tif len(msg) > 200 {\n\t\tmsg = msg[:200]\n\t}\n\treturn msg\n}\n", 1},
		{"N em constante nomeada", "package p\nconst max = 50\nfunc f(s string) string {\n\ts = s[:max]\n\treturn s\n}\n", 1},
		{"corte dentro de TrimSpace", "package p\nfunc f(s string) string {\n\ts = strings.TrimSpace(s[:15])\n\treturn s\n}\n", 1},
		{"texto vindo de Error()", "package p\nfunc f(e error) string {\n\tm := e.Error()\n\tm = m[:160]\n\treturn m\n}\n", 1},
		{"N em variável (busca de delimitador) não é corte fixo", "package p\nfunc f(s string, n int) string {\n\ts = s[:n]\n\treturn s\n}\n", 0},
		{"h[:strings.Index(...)] não é corte fixo", "package p\nfunc f(h string) string {\n\th = h[:strings.Index(h, \":\")]\n\treturn h\n}\n", 0},
		{"s[:len(s)-1] não é corte fixo", "package p\nfunc f(s string) string {\n\ts = s[:len(s)-1]\n\treturn s\n}\n", 0},
		{"strings.Fields devolve fatia", "package p\nfunc f(q string) []string {\n\tws := strings.Fields(q)\n\tif len(ws) > 5 {\n\t\tws = ws[:5]\n\t}\n\treturn ws\n}\n", 0},
		{"var []string não é texto", "package p\nfunc f() []string {\n\tvar xs []string\n\txs = xs[:3]\n\treturn xs\n}\n", 0},
		{"slice de bytes não é texto", "package p\nfunc f(b []byte) []byte {\n\tb = b[:5]\n\treturn b\n}\n", 0},
		{"cópia de []byte não é texto", "package p\nfunc f(b []byte) []byte {\n\tcab := b\n\tif len(cab) > 2048 {\n\t\tcab = cab[:2048]\n\t}\n\treturn cab\n}\n", 0},
		{"conversão []byte não é texto", "package p\nfunc f(s string) []byte {\n\tb := []byte(s)\n\tb = b[:5]\n\treturn b\n}\n", 0},
		{"marcador com motivo libera", "package p\nfunc f(s string) string {\n\t//texto:ok ASCII por definição\n\ts = s[:10]\n\treturn s\n}\n", 0},
		{"marcador sem motivo não libera", "package p\nfunc f(s string) string {\n\t//texto:ok\n\ts = s[:15]\n\treturn s\n}\n", 1},
		{"LimitarBytes passa", "package p\nfunc f(s string) string {\n\ts = LimitarBytes(s, 15)\n\treturn s\n}\n", 0},
		{"corte sem início (s[2:]) não é corte da guarda", "package p\nfunc f(s string) string {\n\ts = s[2:]\n\treturn s\n}\n", 0},
		{"campo de texto cortado por byte é achado", "package p\ntype T struct{ Msg string }\nfunc f(t *T) {\n\tt.Msg = t.Msg[:300]\n}\n", 1},
		{"campo com caminho mais longo (a.b.c) também é achado", "package p\nfunc f(t *T) {\n\tt.Cab.Msg = t.Cab.Msg[:300]\n}\n", 1},
		{"campo fatia marcado com //texto:ok passa", "package p\ntype T struct{ Itens []int }\nfunc f(t *T) {\n\t//texto:ok fatia de inteiros, não texto\n\tt.Itens = t.Itens[:10]\n}\n", 0},
		{"campo fatia sem marcador é achado (o marcador é o que libera)", "package p\ntype T struct{ Itens []int }\nfunc f(t *T) {\n\tt.Itens = t.Itens[:10]\n}\n", 1},
		{"campo com N calculado não é corte fixo", "package p\nfunc f(t *T) {\n\tt.Msg = t.Msg[:len(t.Msg)-1]\n}\n", 0},
		{"campo cortado por outro campo não é o mesmo alvo", "package p\nfunc f(t *T) {\n\tt.Msg = t.Outro[:300]\n}\n", 0},
		{"campo LimitarBytes passa", "package p\nfunc f(t *T) {\n\tt.Msg = texto.LimitarBytes(t.Msg, 300)\n}\n", 0},
		{"índice não é alvo (m[k] = m[k][:N] fica de fora)", "package p\nfunc f(m map[string]string) {\n\tm[\"k\"] = m[\"k\"][:300]\n}\n", 0},
	}
	for _, c := range casos {
		achados := achadosCorteBytes([]arqtest.Fonte{arqtest.Plantada(t, "x.go", c.src)})
		if len(achados) != c.quer {
			t.Errorf("%s: achados = %d, queria %d", c.nome, len(achados), c.quer)
		}
	}
}
