package db

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/arqtest"
)

func TestUnicaEmCampo(t *testing.T) {
	unica := &pgconn.PgError{Code: "23505", ConstraintName: "a_uq"}
	outra := &pgconn.PgError{Code: "23503", ConstraintName: "a_uq"}
	casos := []struct {
		nome  string
		err   error
		rest  []string
		campo bool // vira erro de campo
	}{
		{"sem erro", nil, nil, false},
		{"erro que não é do banco", errors.New("boom"), nil, false},
		{"outro código do Postgres", outra, nil, false},
		{"sem restrição, qualquer unicidade", unica, nil, true},
		{"embrulhado", fmt.Errorf("gravando: %w", unica), nil, true},
		{"restrição certa", unica, []string{"a_uq"}, true},
		{"erro de outra restrição", unica, []string{"b_uq"}, false},
		{"conflito da aplicação não é unicidade", &apperr.Error{Kind: apperr.KindConflict, Msg: "x"}, nil, false},
	}
	for _, c := range casos {
		got := UnicaEmCampo(c.err, "email", "Já existe.", c.rest...)
		if !c.campo {
			if got != c.err {
				t.Errorf("%s: devia voltar como veio, veio %#v", c.nome, got)
			}
			continue
		}
		e, ok := apperr.As(got)
		if !ok || e.Kind != apperr.KindInvalid || e.Fields["email"] != "Já existe." || len(e.Fields) != 1 {
			t.Errorf("%s: esperava erro de campo email, veio %#v", c.nome, got)
		}
	}
}

func TestUnicaEmConflito(t *testing.T) {
	unica := &pgconn.PgError{Code: "23505", ConstraintName: "a_uq"}
	outra := &pgconn.PgError{Code: "23503", ConstraintName: "a_uq"}
	casos := []struct {
		nome     string
		err      error
		rest     []string
		conflito bool
	}{
		{"sem erro", nil, nil, false},
		{"erro que não é do banco", errors.New("boom"), nil, false},
		{"outro código do Postgres", outra, nil, false},
		{"sem restrição, qualquer unicidade", unica, nil, true},
		{"embrulhado", fmt.Errorf("gravando: %w", unica), nil, true},
		{"restrição certa", unica, []string{"a_uq"}, true},
		{"uma de várias", unica, []string{"b_uq", "a_uq"}, true},
		{"erro de outra restrição", unica, []string{"b_uq"}, false},
		{"erro de validação volta como veio", apperr.Invalid(map[string]string{"x": "y"}), nil, false},
	}
	for _, c := range casos {
		got := UnicaEmConflito(c.err, "Já existe.", c.rest...)
		if !c.conflito {
			if got != c.err {
				t.Errorf("%s: devia voltar como veio, veio %#v", c.nome, got)
			}
			continue
		}
		e, ok := apperr.As(got)
		if !ok || e.Kind != apperr.KindConflict || e.Msg != "Já existe." || len(e.Fields) != 0 {
			t.Errorf("%s: esperava conflito com a mensagem, veio %#v", c.nome, got)
		}
	}
}

func TestConflitoEmCampo(t *testing.T) {
	campoInvalido := func(t *testing.T, err error) {
		t.Helper()
		e, ok := apperr.As(err)
		if !ok || e.Kind != apperr.KindInvalid || e.Fields["nome"] != "Já existe." || len(e.Fields) != 1 {
			t.Fatalf("esperava erro de campo nome, veio %#v", err)
		}
	}
	conflitoComCodigo := func(codigo string) error {
		return &apperr.Error{Kind: apperr.KindConflict, Code: codigo, Msg: "x"}
	}
	t.Run("conflito comum vira erro de campo", func(t *testing.T) {
		campoInvalido(t, ConflitoEmCampo(apperr.Conflict("x"), "nome", "Já existe."))
	})
	t.Run("conflito embrulhado vira erro de campo", func(t *testing.T) {
		campoInvalido(t, ConflitoEmCampo(fmt.Errorf("gravando: %w", apperr.Conflict("x")), "nome", "Já existe."))
	})
	t.Run("índice único vira erro de campo", func(t *testing.T) {
		campoInvalido(t, ConflitoEmCampo(&pgconn.PgError{Code: "23505", ConstraintName: "a_uq"}, "nome", "Já existe."))
	})
	t.Run("código excluído segue conflito", func(t *testing.T) {
		err := conflitoComCodigo("periodo_fechado")
		if got := ConflitoEmCampo(err, "nome", "Já existe.", "periodo_fechado"); got != err {
			t.Fatalf("período fechado devia voltar como veio, veio %#v", got)
		}
	})
	t.Run("versão desatualizada segue conflito", func(t *testing.T) {
		err := conflitoComCodigo("versao_desatualizada")
		if got := ConflitoEmCampo(err, "nome", "Já existe.", "periodo_fechado", "versao_desatualizada"); got != err {
			t.Fatalf("versão desatualizada devia voltar como veio, veio %#v", got)
		}
	})
	t.Run("outro código de conflito não excluído converte", func(t *testing.T) {
		campoInvalido(t, ConflitoEmCampo(conflitoComCodigo("outro"), "nome", "Já existe.", "periodo_fechado"))
	})
	t.Run("outro erro volta como veio", func(t *testing.T) {
		err := errors.New("boom")
		if got := ConflitoEmCampo(err, "nome", "Já existe."); got != err {
			t.Fatalf("got %v", got)
		}
		inv := apperr.NotFound("Grupo")
		if got := ConflitoEmCampo(inv, "nome", "Já existe."); got != inv {
			t.Fatalf("got %v", got)
		}
		if got := ConflitoEmCampo(nil, "nome", "Já existe."); got != nil {
			t.Fatalf("nil virou %v", got)
		}
	})
	t.Run("outra violação do Postgres volta como veio", func(t *testing.T) {
		err := &pgconn.PgError{Code: "23503"}
		if got := ConflitoEmCampo(err, "nome", "Já existe."); got != error(err) {
			t.Fatalf("got %v", got)
		}
	})
}

// unicaNaMao devolve as posições dos `if` de f cuja condição chama db.ViolouUnica e cujo corpo cria um apperr.Invalid
// ou apperr.InvalidMsg à mão (o padrão é db.UnicaEmCampo), ou um conflito (apperr.Conflict ou apperr.KindConflict;
// o padrão é db.UnicaEmConflito). `// unica:ok motivo` na linha do `if` libera o caso (o motivo é obrigatório).
func unicaNaMao(fset *token.FileSet, f *ast.File) []string {
	chama := func(n ast.Node, pkg string, nomes ...string) bool {
		achou := false
		ast.Inspect(n, func(x ast.Node) bool {
			c, ok := x.(*ast.CallExpr)
			if !ok {
				return !achou
			}
			for _, n := range nomes {
				if arqtest.EhSeletor(c.Fun, pkg, n) {
					achou = true
				}
			}
			return !achou
		})
		return achou
	}
	liberadas := arqtest.LinhasMarcadas(fset, f, "unica:ok")
	var achados []string
	ast.Inspect(f, func(n ast.Node) bool {
		ifs, ok := n.(*ast.IfStmt)
		if ok && chama(ifs.Cond, "db", "ViolouUnica") &&
			(chama(ifs.Body, "apperr", "Invalid", "InvalidMsg", "Conflict") || usaKindConflict(ifs.Body)) &&
			!liberadas[fset.Position(ifs.Pos()).Line] {
			achados = append(achados, fset.Position(ifs.Pos()).String())
		}
		return true
	})
	return achados
}

// usaKindConflict diz se n escreve `apperr.KindConflict` (o erro montado à mão com &apperr.Error{Kind: …}).
func usaKindConflict(n ast.Node) bool {
	achou := false
	ast.Inspect(n, func(x ast.Node) bool {
		if e, ok := x.(ast.Expr); ok && arqtest.EhSeletor(e, "apperr", "KindConflict") {
			achou = true
		}
		return !achou
	})
	return achou
}

func TestGuardaUnicaNaMaoEnxergaOCasoPlantado(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"Invalid à mão", `package x
func f(err error) error {
	if db.ViolouUnica(err) {
		return apperr.Invalid(map[string]string{"a": "b"})
	}
	return err
}`, 1},
		{"com nil e restrição", `package x
func f(err error) error {
	if err != nil && db.ViolouUnica(err, "x_uq") {
		return apperr.InvalidMsg("b")
	}
	return err
}`, 1},
		{"liberado", `package x
func f(err error) error {
	if db.ViolouUnica(err) { // unica:ok mensagem montada de outro erro
		return apperr.Invalid(nil)
	}
	return err
}`, 0},
		{"marcador sem motivo não libera", `package x
func f(err error) error {
	if db.ViolouUnica(err) { // unica:ok
		return apperr.Invalid(nil)
	}
	return err
}`, 1},
		{"Conflict à mão", `package x
func f(err error) error {
	if db.ViolouUnica(err) {
		return apperr.Conflict("Já existe.")
	}
	return err
}`, 1},
		{"Conflict à mão com restrição", `package x
func f(err error) error {
	if err != nil && db.ViolouUnica(err, "x_uq") {
		return apperr.Conflict("Já existe.")
	}
	return err
}`, 1},
		{"KindConflict à mão", `package x
func f(err error) error {
	if db.ViolouUnica(err) {
		return &apperr.Error{Kind: apperr.KindConflict, Msg: "Já existe."}
	}
	return err
}`, 1},
		{"Conflict liberado com motivo", `package x
func f(err error) error {
	if db.ViolouUnica(err) { // unica:ok mensagem montada com dado do erro
		return apperr.Conflict("Já existe.")
	}
	return err
}`, 0},
		{"repete em vez de converter", `package x
func f(err error) error {
	if db.ViolouUnica(err) {
		return repete()
	}
	return err
}`, 0},
		{"Invalid fora de unicidade", `package x
func f(err error) error {
	if err != nil {
		return apperr.Invalid(nil)
	}
	return err
}`, 0},
	}
	for _, c := range casos {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", c.src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := unicaNaMao(fset, f); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

// TestArquiteturaSemConflitoLocal reprova uma nova função local `conflito`/`conflitoNome`/`acaoAux`: o padrão
// «conflito vira erro de campo» é db.ConflitoEmCampo e a permissão criar/editar é perms.CriarOuEditar.
func TestArquiteturaSemConflitoLocal(t *testing.T) {
	proibidas := map[string]bool{"conflito": true, "conflitoNome": true, "acaoAux": true}
	var achados, naMao []string
	for _, src := range arqtest.Fontes(t, filepath.Join("..", ".."), arqtest.Opcoes{Comentarios: true}) {
		// db.UnicaEmCampo é o único lugar que troca a violação de unicidade por erro de campo.
		if !strings.HasPrefix(src.Rel, "platform/db/") {
			naMao = append(naMao, unicaNaMao(src.Fset, src.Arquivo)...)
		}
		for _, dcl := range src.Arquivo.Decls {
			if fn, ok := dcl.(*ast.FuncDecl); ok && fn.Recv == nil && proibidas[fn.Name.Name] {
				// platform/edicao.conflito() não recebe erro: é outra coisa (cria o erro de versão).
				if fn.Type.Params.NumFields() == 0 {
					continue
				}
				achados = append(achados, src.Fset.Position(fn.Pos()).String())
			}
		}
	}
	if len(achados) > 0 {
		t.Errorf("use db.ConflitoEmCampo / perms.CriarOuEditar em vez de função local em: %v", achados)
	}
	if len(naMao) > 0 {
		t.Errorf("use db.UnicaEmCampo / db.UnicaEmConflito em vez de `if db.ViolouUnica(...) { apperr.Invalid|Conflict }` em: %v", naMao)
	}
}
