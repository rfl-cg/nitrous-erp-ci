package db

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// SEG-22 (auditoria de segurança): SQL entra sempre com parâmetro `$n`. O que não pode ser parâmetro (nome de tabela, de
// coluna, ORDER BY) só pode vir de constante ou de lista fechada, e o ponto que monta o SQL em tempo de execução leva
// `// x:ok sql: <de onde vem o identificador e por que é fechado>` (motivo não vazio, DUP-65).
//
// A guarda reprova a chamada Query/QueryRow/Exec/Queue cujo texto SQL é montado com fmt.Sprintf, com concatenação de algo que
// não seja literal ou constante, ou com strings.Builder (direto ou por variável local atribuída assim na mesma função).
const paramPrefixo = "param:"

const marcadorSQL = "x:ok sql:"

var chamadasSQL = map[string]bool{"Query": true, "QueryRow": true, "Exec": true, "Queue": true, "CopyFrom": true, "jsonLinhas": true}

// nomesConst junta os nomes declarados em `const` (qualquer pacote): são o que a concatenação pode usar sem marca.
func nomesConst(fontes []arqtest.Fonte) map[string]bool {
	out := map[string]bool{}
	for _, f := range fontes {
		for _, d := range f.Arquivo.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, s := range g.Specs {
					for _, n := range s.(*ast.ValueSpec).Names {
						out[n.Name] = true
					}
				}
			}
		}
	}
	return out
}

// montaSQL diz se e monta texto SQL em tempo de execução. atrib são as atribuições da função (variável → expressões).
func montaSQL(e ast.Expr, consts map[string]bool, atrib map[string][]ast.Expr, vistos map[string]bool) bool {
	switch v := e.(type) {
	case *ast.ParenExpr:
		return montaSQL(v.X, consts, atrib, vistos)
	case *ast.CallExpr:
		if s, ok := v.Fun.(*ast.SelectorExpr); ok {
			if arqtest.EhSeletor(s, "fmt", "Sprintf") {
				return true
			}
			if s.Sel.Name == "String" && len(v.Args) == 0 { // strings.Builder / bytes.Buffer
				return true
			}
		}
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return false
		}
		return operandoDinamico(v.X, consts, atrib, vistos) || operandoDinamico(v.Y, consts, atrib, vistos)
	case *ast.Ident:
		if vistos[v.Name] {
			return false
		}
		vistos[v.Name] = true
		for _, a := range atrib[v.Name] {
			if montaSQL(a, consts, atrib, vistos) {
				return true
			}
		}
	}
	return false
}

func operandoDinamico(e ast.Expr, consts map[string]bool, atrib map[string][]ast.Expr, vistos map[string]bool) bool {
	switch v := e.(type) {
	case *ast.BasicLit, *ast.CallExpr, *ast.SelectorExpr, *ast.IndexExpr:
		if c, ok := v.(*ast.CallExpr); ok {
			return montaSQL(c, consts, atrib, vistos)
		}
		return false
	case *ast.ParenExpr:
		return operandoDinamico(v.X, consts, atrib, vistos)
	case *ast.Ident:
		// concatenar fragmentos locais (`" WHERE "+strings.Join(onde, " AND ")`) é o jeito de montar filtro com $n; só vira achado
		// o parâmetro da função (texto que veio de quem chamou) ou variável montada com Sprintf/Builder.
		if consts[v.Name] {
			return false
		}
		if atrib[paramPrefixo+v.Name] != nil {
			return true
		}
		return montaSQL(v, consts, atrib, vistos)
	case *ast.BinaryExpr:
		return v.Op != token.ADD || operandoDinamico(v.X, consts, atrib, vistos) || operandoDinamico(v.Y, consts, atrib, vistos)
	}
	return false
}

// achadosSQL devolve os pontos do arquivo que montam SQL sem a marca com motivo.
func achadosSQL(f arqtest.Fonte, consts map[string]bool) []string {
	var out []string
	for _, p := range arqtest.SemMotivo(f.Fset, f.Arquivo, marcadorSQL) {
		out = append(out, arqtest.Achado(f, p, "marcador `x:ok sql:` sem motivo"))
	}
	confere := func(corpo *ast.BlockStmt, params []string) {
		atrib := map[string][]ast.Expr{}
		for _, p := range params {
			atrib[paramPrefixo+p] = []ast.Expr{nil}
		}
		ast.Inspect(corpo, func(n ast.Node) bool {
			if a, ok := n.(*ast.AssignStmt); ok && len(a.Lhs) == len(a.Rhs) {
				for i, l := range a.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						r := a.Rhs[i]
						if a.Tok == token.ADD_ASSIGN {
							r = &ast.BinaryExpr{X: l, Op: token.ADD, Y: r}
						}
						atrib[id.Name] = append(atrib[id.Name], r)
					}
				}
			}
			return true
		})
		ast.Inspect(corpo, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			nome, primeiro, ultimo := "", 0, 1 // o texto SQL é o argumento 0 (Batch.Queue) ou 1 (depois do ctx)
			switch fn := c.Fun.(type) {
			case *ast.SelectorExpr:
				nome = fn.Sel.Name
			case *ast.Ident:
				nome = fn.Name
				if nome == "jsonLinhas" { // relatorios: jsonLinhas(ctx, tx, sql, args)
					primeiro, ultimo = 2, 2
				}
			}
			if !chamadasSQL[nome] {
				return true
			}
			for i, a := range c.Args {
				if i < primeiro || i > ultimo {
					continue
				}
				if montaSQL(a, consts, atrib, map[string]bool{}) && !arqtest.Liberada(f, c.Pos(), marcadorSQL) {
					out = append(out, arqtest.Achado(f, c.Pos(), "SQL montado em tempo de execução ("+nome+"): use parâmetro $n; identificador de constante ou lista fechada leva `// x:ok sql: <motivo>`"))
					break
				}
			}
			return true
		})
	}
	// cada função (declarada ou literal) é analisada com as suas atribuições; literais aninhados repetem o achado do pai, então desduplica.
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.FuncDecl:
			if v.Body != nil {
				var params []string
				for _, l := range v.Type.Params.List {
					if arqtest.EhIdent(l.Type, "string") {
						for _, n := range l.Names {
							params = append(params, n.Name)
						}
					}
				}
				confere(v.Body, params)
			}
		}
		return true
	})
	sort.Strings(out)
	uniq := out[:0]
	for i, s := range out {
		if i == 0 || s != out[i-1] {
			uniq = append(uniq, s)
		}
	}
	return uniq
}

func TestGuardaSQLMontadoEmTempoDeExecucao(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{Comentarios: true})
	consts := nomesConst(fontes)
	for _, f := range fontes {
		for _, a := range achadosSQL(f, consts) {
			t.Error(a)
		}
	}
}

func TestGuardaSQLPlantada(t *testing.T) {
	casos := []struct {
		nome, src string
		quer      int
	}{
		{"sprintf com parametro de funcao", "package p\nfunc f(tx T, col string) {\n\ttx.Query(ctx, fmt.Sprintf(`SELECT %s FROM x`, col))\n}\n", 1},
		{"concatenacao com parametro", "package p\nfunc f(tx T, w string) {\n\ttx.Exec(ctx, `DELETE FROM x WHERE `+w)\n}\n", 1},
		{"variavel montada antes", "package p\nfunc f(tx T, o string) {\n\tq := fmt.Sprintf(`SELECT 1 ORDER BY %s`, o)\n\ttx.QueryRow(ctx, q)\n}\n", 1},
		{"builder", "package p\nfunc f(tx T) {\n\tvar b strings.Builder\n\tb.WriteString(x)\n\ttx.Query(ctx, b.String())\n}\n", 1},
		{"marcado com motivo", "package p\nfunc f(tx T, col string) {\n\t// x:ok sql: col vem de lista fechada\n\ttx.Query(ctx, fmt.Sprintf(`SELECT %s`, col))\n}\n", 0},
		{"marcador sem motivo", "package p\nfunc f(tx T, col string) {\n\t// x:ok sql:\n\ttx.Query(ctx, fmt.Sprintf(`SELECT %s`, col))\n}\n", 2},
		{"literal e constante", "package p\nconst cols = `a, b`\nfunc f(tx T) {\n\ttx.Query(ctx, `SELECT `+cols+` FROM x WHERE id = $1`, id)\n}\n", 0},
		{"parametro $n", "package p\nfunc f(tx T, id string) {\n\ttx.Query(ctx, `SELECT 1 WHERE id = $1`, \"%\"+id)\n}\n", 0},
	}
	for _, c := range casos {
		f := arqtest.Plantada(t, c.nome+".go", c.src)
		consts := nomesConst([]arqtest.Fonte{f})
		if got := achadosSQL(f, consts); len(got) != c.quer {
			t.Errorf("%s: %d achado(s), quer %d: %v", c.nome, len(got), c.quer, got)
		}
	}
}

// DUP-178: o «endereço principal da pessoa» tem dono único, o pacote platform/endereco (`endereco.Lateral` para junção,
// `endereco.Principal` para leitura pontual). `FROM pessoa_enderecos` seguido de `ORDER BY … principal` fora dele reprova: cada
// cópia da consulta é um ponto a mais para achar quando a regra do «principal» mudar.
var reEnderecoPrincipal = regexp.MustCompile("(?is)FROM\\s+pessoa_enderecos\\b[^;`]*?ORDER\\s+BY\\s+(?:\\w+\\.)?principal\\b")

// donoEndereco é a pasta (relativa a api/internal) que pode escrever a ordem do endereço principal.
const donoEndereco = "platform/endereco/"

// enderecoPrincipalRepetido devolve um achado por consulta do endereço principal escrita fora do dono (só código: o texto num
// comentário não conta).
func enderecoPrincipalRepetido(f arqtest.Fonte) []string {
	if strings.HasPrefix(f.Rel, donoEndereco) {
		return nil
	}
	var out []string
	for range reEnderecoPrincipal.FindAll(arqtest.SemComentarios(f.Texto), -1) {
		out = append(out, f.Rel+": consulta do endereço principal da pessoa fora de platform/endereco: use endereco.Lateral (junção) ou endereco.Principal (leitura pontual)")
	}
	return out
}

func TestGuardaEnderecoPrincipalSoAqui(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{SemParse: true}) {
		for _, a := range enderecoPrincipalRepetido(f) {
			t.Error(a)
		}
	}
}

func TestGuardaEnderecoPrincipalPlantada(t *testing.T) {
	casos := []struct {
		nome, rel, src string
		quer           int
	}{
		{"lateral com alias", "x/a.go", "var q = `LEFT JOIN LATERAL (SELECT * FROM pessoa_enderecos x WHERE x.pessoa_id = p.id ORDER BY x.principal DESC, x.ordem LIMIT 1) e ON true`", 1},
		{"leitura pontual", "x/a.go", "var q = `SELECT uf FROM pessoa_enderecos WHERE pessoa_id = $1 ORDER BY principal DESC, ordem LIMIT 1`", 1},
		{"em várias linhas", "x/a.go", "var q = `SELECT uf\n\tFROM pessoa_enderecos\n\tWHERE pessoa_id = $1\n\tORDER BY principal DESC`", 1},
		{"dois no arquivo", "x/a.go", "var a = `FROM pessoa_enderecos ORDER BY principal`\nvar b = `FROM pessoa_enderecos e WHERE 1=1 ORDER BY e.principal DESC`", 2},
		{"o dono pode", "platform/endereco/endereco.go", "var q = `FROM pessoa_enderecos WHERE pessoa_id = $1 ORDER BY principal DESC, ordem, id`", 0},
		{"lista de todos os endereços (sem principal)", "x/a.go", "var q = `SELECT * FROM pessoa_enderecos WHERE pessoa_id = $1 ORDER BY ordem`", 0},
		{"filtro pelo marcador, sem ordenar", "x/a.go", "var q = `EXISTS(SELECT 1 FROM pessoa_enderecos e WHERE e.pessoa_id = c.id AND e.principal)`", 0},
		{"outra tabela ordenada por principal", "x/a.go", "var q = `SELECT 1 FROM outra ORDER BY principal`", 0},
		{"consultas separadas", "x/a.go", "var a = `DELETE FROM pessoa_enderecos WHERE pessoa_id = $1`\nvar b = `SELECT 1 FROM outra ORDER BY principal`", 0},
		{"comentário", "x/a.go", "// FROM pessoa_enderecos ORDER BY principal\nfunc f() {}", 0},
	}
	for _, c := range casos {
		f := arqtest.Fonte{Rel: c.rel, Texto: []byte("package p\n" + c.src + "\n")}
		if got := enderecoPrincipalRepetido(f); len(got) != c.quer {
			t.Errorf("%s: %d achado(s), quer %d: %v", c.nome, len(got), c.quer, got)
		}
	}
}
