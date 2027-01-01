package arquitetura

import (
	"go/ast"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/liberacao"
)

// SAAS-03: excluir, cancelar, encerrar, consultar, revogar, pausar e afins nunca dependem do plano. A guarda segue, dentro de cada pacote,
// as chamadas de toda função com nome de operação dessas e reprova a que chega a um perms.Require de permissão bloqueável sem
// perms.SemPlano (ou SemPlanoSe). Operação nova desse tipo entra marcada, ou aqui, com o motivo, em retiradaQueDependeDoPlano.

var verboDeRetirada = regexp.MustCompile(`^(?i:cancelar|encerrar|excluir|remover|apagar|desfazer|desvincular|desativar|revogar|pausar|consultar|conciliar|conferir|listar|obter|historico|exportar|imprimir|baixar|modelo|enviaremail|enviarlink|cartacorrecao|disponibilidade|limpar|retirar|arquivar|descartar|dispensar|desconectar|desligar|interromper|parar)([A-Z_]|$)`)

// retiradaQueDependeDoPlano: «pacote.Função» → por que o plano vale para ela.
var retiradaQueDependeDoPlano = map[string]string{}

// ehSemPlano diz se a expressão é perms.SemPlano(…) ou perms.SemPlanoSe(…).
func ehSemPlano(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	s, ok := c.Fun.(*ast.SelectorExpr)
	return ok && (s.Sel.Name == "SemPlano" || s.Sel.Name == "SemPlanoSe")
}

// textoConstante resolve a permissão escrita como texto, constante do pacote ou de outro pacote, ou soma delas; vazio = só se sabe rodando.
func textoConstante(e ast.Expr, pacote string, consts map[string]map[string]ast.Expr, fundo int) string {
	if fundo > 5 {
		return ""
	}
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			s, _ := strconv.Unquote(v.Value)
			return s
		}
	case *ast.Ident:
		if x, ok := consts[pacote][v.Name]; ok {
			return textoConstante(x, pacote, consts, fundo+1)
		}
	case *ast.SelectorExpr:
		if p, ok := v.X.(*ast.Ident); ok {
			for dir, cs := range consts {
				if x, ok := cs[v.Sel.Name]; ok && path.Base(dir) == p.Name {
					return textoConstante(x, dir, consts, fundo+1)
				}
			}
		}
	case *ast.BinaryExpr:
		a, b := textoConstante(v.X, pacote, consts, fundo+1), textoConstante(v.Y, pacote, consts, fundo+1)
		if a != "" && b != "" {
			return a + b
		}
	}
	return ""
}

func retiradasPresasAoPlano(arquivos []arquivo) (achados []string, marcadas int) {
	consts := map[string]map[string]ast.Expr{}
	funcs := map[string]map[string][]*ast.FuncDecl{}
	for _, a := range arquivos {
		if consts[a.pacote] == nil {
			consts[a.pacote], funcs[a.pacote] = map[string]ast.Expr{}, map[string][]*ast.FuncDecl{}
		}
		for _, d := range a.ast.Decls {
			switch v := d.(type) {
			case *ast.FuncDecl:
				funcs[a.pacote][v.Name.Name] = append(funcs[a.pacote][v.Name.Name], v)
			case *ast.GenDecl:
				for _, sp := range v.Specs {
					if c, ok := sp.(*ast.ValueSpec); ok && v.Tok == token.CONST && len(c.Names) == len(c.Values) {
						for i, n := range c.Names {
							consts[a.pacote][n.Name] = c.Values[i]
						}
					}
				}
			}
		}
	}
	for pacote, fs := range funcs {
		presas, chama := map[string][]string{}, map[string][]string{}
		for nome, decls := range fs {
			for _, d := range decls {
				if d.Body == nil {
					continue
				}
				ast.Inspect(d.Body, func(n ast.Node) bool {
					c, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					alvo := ""
					switch f := c.Fun.(type) {
					case *ast.Ident:
						alvo = f.Name
					case *ast.SelectorExpr:
						x, ok := f.X.(*ast.Ident)
						if !ok {
							return true
						}
						if x.Name == "perms" && (f.Sel.Name == "Require" || f.Sel.Name == "RequireHumano") && len(c.Args) >= 2 {
							if ehSemPlano(c.Args[0]) {
								marcadas++
							} else if p := textoConstante(c.Args[1], pacote, consts, 0); p != "" && liberacao.ServicoDaPermissao(p) != "" {
								presas[nome] = append(presas[nome], p)
							}
							return true
						}
						alvo = f.Sel.Name
					}
					// a chamada que já leva o contexto sem plano não propaga o bloqueio
					if _, local := fs[alvo]; local && alvo != nome && !slices.ContainsFunc(c.Args, ehSemPlano) {
						chama[nome] = append(chama[nome], alvo)
					}
					return true
				})
			}
		}
		var alcanca func(nome string, visto map[string]bool) []string
		alcanca = func(nome string, visto map[string]bool) []string {
			if visto[nome] {
				return nil
			}
			visto[nome] = true
			out := slices.Clone(presas[nome])
			for _, c := range chama[nome] {
				out = append(out, alcanca(c, visto)...)
			}
			return out
		}
		for nome := range fs {
			if !verboDeRetirada.MatchString(nome) {
				continue
			}
			chave := pacote + "." + nome
			if p := alcanca(nome, map[string]bool{}); len(p) > 0 && retiradaQueDependeDoPlano[chave] == "" {
				slices.Sort(p)
				achados = append(achados, chave+": exige "+strings.Join(slices.Compact(p), ", ")+" sem perms.SemPlano")
			}
		}
	}
	slices.Sort(achados)
	return achados, marcadas
}

func TestRetiradaNaoDependeDoPlano(t *testing.T) {
	achados, marcadas := retiradasPresasAoPlano(carregar(t))
	for _, a := range achados {
		t.Error(a + ": use perms.Require(perms.SemPlano(ctx), …), porque o plano não pode impedir esta operação")
	}
	if marcadas < 30 {
		t.Fatalf("só %d conferências marcadas com SemPlano: a guarda deixou de enxergar o código", marcadas)
	}
}
