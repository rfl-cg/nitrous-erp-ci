package db_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-67b: TestConferirIdsPorEntidade só prova as entidades que o catálogo tem ao carregar, e a entidade de um módulo só entra
// no catálogo se o pacote dela for importado. Esta guarda (sem banco) exige que todo pacote que chama db.RegistrarEntidade
// esteja nos imports de confere_banco_test.go: um módulo novo esquecido ali ficaria sem o teste com RLS, calado.

const (
	modulo   = "nitrous/api/"
	pacoteDB = "nitrous/api/internal/platform/db"
)

// pacotesQueRegistram devolve o caminho de import de cada pacote cujos fontes chamam db.RegistrarEntidade (com o nome que o
// arquivo dá ao import de platform/db), em ordem e sem repetir.
func pacotesQueRegistram(fontes []arqtest.Fonte) []string {
	var out []string
	for _, src := range fontes {
		nome := ""
		for _, imp := range src.Arquivo.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == pacoteDB {
				nome = "db"
				if imp.Name != nil {
					nome = imp.Name.Name
				}
			}
		}
		if nome == "" || nome == "_" {
			continue
		}
		achou := false
		ast.Inspect(src.Arquivo, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if ok && sel.Sel.Name == "RegistrarEntidade" {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == nome {
					achou = true
				}
			}
			return !achou
		})
		if pac := modulo + path.Dir(src.Rel); achou && !slices.Contains(out, pac) {
			out = append(out, pac)
		}
	}
	slices.Sort(out)
	return out
}

func importsDe(t *testing.T, arquivo string) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), arquivo, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		out[p] = true
	}
	return out
}

func TestTesteDoCatalogoImportaQuemRegistra(t *testing.T) {
	raiz := filepath.Join("..", "..", "..")
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal", "cmd"}})
	registram := pacotesQueRegistram(fontes)
	if len(registram) == 0 {
		t.Fatal("nenhum pacote chama db.RegistrarEntidade: a guarda não está lendo o código")
	}
	imports := importsDe(t, "confere_banco_test.go")
	for _, p := range registram {
		if !imports[p] {
			t.Errorf("%s chama db.RegistrarEntidade mas confere_banco_test.go não o importa (`_ %q`): as entidades dele ficam sem o teste com RLS", p, p)
		}
	}
}

func TestGuardaRegistroAchaQuemRegistra(t *testing.T) {
	fontes := []arqtest.Fonte{
		arqtest.Plantada(t, "internal/a/x.go", "package a\n\nimport \"nitrous/api/internal/platform/db\"\n\nvar e = db.RegistrarEntidade(\"a.x\", \"x\", \"\")\n"),
		arqtest.Plantada(t, "internal/a/y.go", "package a\n\nimport \"nitrous/api/internal/platform/db\"\n\nvar e2 = db.RegistrarEntidade(\"a.y\", \"y\", \"\")\n"),
		arqtest.Plantada(t, "internal/b/x.go", "package b\n\nimport pdb \"nitrous/api/internal/platform/db\"\n\nvar e = pdb.RegistrarEntidade(\"b.x\", \"x\", \"\")\n"),
		// só usa o catálogo, não registra
		arqtest.Plantada(t, "internal/c/x.go", "package c\n\nimport \"nitrous/api/internal/platform/db\"\n\nvar e = db.Lojas\n"),
		// outro pacote com uma função de mesmo nome
		arqtest.Plantada(t, "internal/d/x.go", "package d\n\nimport \"nitrous/api/internal/outro/db\"\n\nvar e = db.RegistrarEntidade(\"d\")\n"),
	}
	got := pacotesQueRegistram(fontes)
	quer := []string{"nitrous/api/internal/a", "nitrous/api/internal/b"}
	if !slices.Equal(got, quer) {
		t.Fatalf("pacotes = %v, quer %v", got, quer)
	}
}
