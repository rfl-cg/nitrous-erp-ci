package arqtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"strings"
	"testing"
)

func TestNomesImport(t *testing.T) {
	const huma = "github.com/danielgtaylor/huma/v2"
	casos := []struct {
		nome, imports, caminho, padrao string
		quer                           []string
	}{
		{"sem alias usa o padrão", `"strings"`, "strings", "strings", []string{"strings"}},
		{"padrão diferente do caminho", `"` + huma + `"`, huma, "huma", []string{"huma"}},
		{"alias", `s "strings"`, "strings", "strings", []string{"s"}},
		{"blank fica de fora", `_ "strings"`, "strings", "strings", nil},
		{"ponto fica de fora", `. "strings"`, "strings", "strings", nil},
		{"não importa", `"bytes"`, "strings", "strings", nil},
		{"duas vezes", "\"crypto/rand\"\n\tr2 \"crypto/rand\"", "crypto/rand", "rand", []string{"rand", "r2"}},
		{"blank e alias", "_ \"strings\"\n\ts \"strings\"", "strings", "strings", []string{"s"}},
	}
	for _, c := range casos {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\nimport (\n\t"+c.imports+"\n)\n", parser.ImportsOnly)
		if err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if got := NomesImport(f, c.caminho, c.padrao); !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s: NomesImport=%v, quer %v", c.nome, got, c.quer)
		}
		if got, quer := Importa(f, c.caminho), !strings.Contains(c.nome, "não importa"); got != quer {
			t.Errorf("%s: Importa=%v, quer %v", c.nome, got, quer)
		}
	}
}

func TestImports(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\nimport (\n\t\"net/http\"\n\th \"github.com/danielgtaylor/huma/v2\"\n\t_ \"embed\"\n\t. \"strings\"\n)\n", parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	quer := []Import{{"net/http", "http"}, {"github.com/danielgtaylor/huma/v2", "h"}, {"embed", "_"}, {"strings", "."}}
	if got := Imports(f, nil); !reflect.DeepEqual(got, quer) {
		t.Errorf("Imports=%v, quer %v", got, quer)
	}
	if got := Imports(f, func(string) string { return "p" })[0].Nome; got != "p" {
		t.Errorf("padrão: %q", got)
	}
}

func TestEhIdentEEhSeletor(t *testing.T) {
	expr := func(src string) ast.Expr {
		e, err := parser.ParseExpr(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		return e
	}
	if !EhIdent(expr("nil"), "nil") || EhIdent(expr("nulo"), "nil") || EhIdent(expr("x.nil"), "nil") {
		t.Error("EhIdent")
	}
	casos := []struct {
		src, x, nome string
		quer         bool
	}{
		{"strings.Join", "strings", "Join", true},
		{"strings.Join", "strings", "Fields", false},
		{"s.Join", "strings", "Join", false},
		{"strings.Join", "strings", "", true},
		{"strings.Join", "", "Join", false},
		{"a.b.Join", "b", "Join", false},
		{"Join", "strings", "Join", false},
	}
	if !EhSeletorDe(expr("r2.Read"), []string{"rand", "r2"}, "Read") || EhSeletorDe(expr("r3.Read"), []string{"rand", "r2"}, "Read") || EhSeletorDe(expr("rand.Read"), nil, "Read") {
		t.Error("EhSeletorDe")
	}
	for _, c := range casos {
		if got := EhSeletor(expr(c.src), c.x, c.nome); got != c.quer {
			t.Errorf("EhSeletor(%s, %q, %q)=%v, quer %v", c.src, c.x, c.nome, got, c.quer)
		}
	}
}
