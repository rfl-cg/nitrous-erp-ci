package db

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"nitrous/api/internal/platform/arqtest"
)

func TestViolouUnica(t *testing.T) {
	unica := &pgconn.PgError{Code: "23505", ConstraintName: "a_uq"}
	outra := &pgconn.PgError{Code: "23503", ConstraintName: "a_uq"}
	casos := []struct {
		nome string
		err  error
		rest []string
		want bool
	}{
		{"nil", nil, nil, false},
		{"erro comum", errors.New("boom"), nil, false},
		{"direto", unica, nil, true},
		{"embrulhado", fmt.Errorf("gravando: %w", unica), nil, true},
		{"embrulhado duas vezes", fmt.Errorf("x: %w", fmt.Errorf("y: %w", unica)), nil, true},
		{"restrição certa", unica, []string{"a_uq"}, true},
		{"restrição errada", unica, []string{"b_uq"}, false},
		{"uma de várias", unica, []string{"b_uq", "a_uq"}, true},
		{"outro código", outra, nil, false},
		{"só texto não conta", errors.New("SQLSTATE 23505"), nil, false},
	}
	for _, c := range casos {
		if got := ViolouUnica(c.err, c.rest...); got != c.want {
			t.Errorf("%s: got %v, want %v", c.nome, got, c.want)
		}
	}
}

// opcoesForaDoDb é o que as guardas de fonte de platform/db percorrem: api/internal e api/cmd, sem os testes e sem os arquivos
// que estão direto em platform/db (a subpasta dbtest entra).
var opcoesForaDoDb = arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, PularPastas: []string{"internal/platform/db"}, Comentarios: true}

// semSQLSTATE é o padrão de um SQLSTATE do Postgres (5 caracteres, maiúsculas e dígitos, com ao menos um dígito).
var semSQLSTATE = regexp.MustCompile(`^[0-9A-Z]{5}$`)

// ehCode diz se e é um acesso a campo chamado Code (o SQLSTATE de um *pgconn.PgError).
func ehCode(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Code"
}

// Guarda de arquitetura: SQLSTATE do Postgres só é escrito em platform/db (use db.ViolouUnica, db.Violou e as constantes PG*).
// Olha comparações de string com um campo .Code (switch, ==, HasPrefix; comentários podem citar o código) em api/internal e api/cmd. Código próprio (RAISE com
// ERRCODE de migration) ou literal que só parece SQLSTATE leva `//sqlstate:ok motivo` na linha.
func TestArquiteturaSemSQLSTATEForaDoDb(t *testing.T) {
	var achados []string
	for _, src := range arqtest.Fontes(t, filepath.Join("..", "..", ".."), opcoesForaDoDb) {
		fset, f := src.Fset, src.Arquivo
		liberadas := arqtest.LinhasMarcadas(fset, f, "sqlstate:ok")
		acha := func(l ast.Expr) {
			lit, ok := l.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return
			}
			v, err := strconv.Unquote(lit.Value)
			if err != nil || !semSQLSTATE.MatchString(v) || !strings.ContainsAny(v, "0123456789") {
				return
			}
			if pos := fset.Position(lit.Pos()); !liberadas[pos.Line] {
				achados = append(achados, pos.String())
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				// o SQLSTATE de unicidade é reprovado em qualquer lugar, como antes
				if x.Kind == token.STRING && (x.Value == `"23505"` || x.Value == "`23505`") && !liberadas[fset.Position(x.Pos()).Line] {
					achados = append(achados, fset.Position(x.Pos()).String())
				}
			case *ast.BinaryExpr: // pg.Code == "55P03"
				if x.Op == token.EQL || x.Op == token.NEQ {
					if ehCode(x.X) {
						acha(x.Y)
					}
					if ehCode(x.Y) {
						acha(x.X)
					}
				}
			case *ast.CaseClause: // switch pg.Code { case "23503": }
				for _, e := range x.List {
					acha(e)
				}
			case *ast.CallExpr: // strings.HasPrefix(pg.Code, "22")
				for i, a := range x.Args {
					if ehCode(a) && i+1 < len(x.Args) {
						acha(x.Args[i+1])
					}
				}
			}
			return true
		})
	}
	if len(achados) > 0 {
		t.Errorf("SQLSTATE fora de platform/db (use db.Violou/db.ViolouUnica com as constantes PG*, ou //sqlstate:ok motivo) em: %v", achados)
	}
}

// nomeDeIndice é o formato de um nome de índice ou constraint do Postgres: palavras em minúsculas ligadas por _ (ao menos um _).
var nomeDeIndice = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)+$`)

// ehErrorCall diz se e é uma chamada x.Error() (o texto de um erro).
func ehErrorCall(e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 0 {
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Error"
}

// textoErroFora devolve as posições onde um arquivo Go procura nome de índice no TEXTO de um erro:
// strings.Contains(err.Error(), "nome_do_indice") (também HasPrefix, HasSuffix, Index e EqualFold). Texto de erro muda com o driver e o Postgres;
// use db.ViolouUnica(err, "índice"). Exceção: `// texto-erro:ok motivo` na linha.
func textoErroFora(fset *token.FileSet, f *ast.File) []string {
	liberadas := arqtest.LinhasMarcadas(fset, f, "texto-erro:ok")
	var achados []string
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !arqtest.EhSeletor(c.Fun, "strings", "") || len(c.Args) != 2 {
			return true
		}
		if !ehErrorCall(c.Args[0]) {
			return true
		}
		lit, ok := c.Args[1].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if v, err := strconv.Unquote(lit.Value); err != nil || !nomeDeIndice.MatchString(v) {
			return true
		}
		if pos := fset.Position(c.Pos()); !liberadas[pos.Line] {
			achados = append(achados, pos.String())
		}
		return true
	})
	return achados
}

// Guarda de arquitetura: nome de índice ou constraint não se procura no texto do erro fora de platform/db (use db.ViolouUnica com o nome).
func TestArquiteturaSemTextoDeErroParaIndice(t *testing.T) {
	var achados []string
	for _, src := range arqtest.Fontes(t, filepath.Join("..", "..", ".."), opcoesForaDoDb) {
		achados = append(achados, textoErroFora(src.Fset, src.Arquivo)...)
	}
	if len(achados) > 0 {
		t.Errorf("nome de índice no texto do erro (use db.ViolouUnica(err, \"índice\"), ou // texto-erro:ok motivo) em: %v", achados)
	}
}

// O detector pega o padrão antigo, respeita a exceção e ignora o que não é nome de índice.
func TestTextoErroDetector(t *testing.T) {
	casos := []struct {
		nome, src string
		want      int
	}{
		{"contains", `strings.Contains(err.Error(), "users_email_uq")`, 1},
		{"hasprefix", `strings.HasPrefix(e.Error(), "a_b_key")`, 1},
		{"marcador só com espaços", `strings.Contains(err.Error(), "limite_de_usos") // texto-erro:ok   `, 1},
		{"exceção", `strings.Contains(err.Error(), "limite_de_usos") // texto-erro:ok mensagem nossa`, 0},
		{"marcador sem motivo", `strings.Contains(err.Error(), "limite_de_usos") // texto-erro:ok`, 1},
		{"palavra solta", `strings.Contains(err.Error(), "certificate")`, 0},
		{"mensagem com espaço", `strings.Contains(err.Error(), "tuple concurrently updated")`, 0},
		{"não é Error()", `strings.Contains(nome, "a_b_uq")`, 0},
	}
	for _, c := range casos {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", "package x\nvar _ = "+c.src+"\n", parser.ParseComments)
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if got := len(textoErroFora(fset, f)); got != c.want {
			t.Errorf("%s: got %d, want %d", c.nome, got, c.want)
		}
	}
}
