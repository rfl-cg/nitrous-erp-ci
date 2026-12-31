package arqtest

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func escreve(t *testing.T, raiz, rel, src string) {
	t.Helper()
	p := filepath.Join(raiz, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Três fontes, duas exceções (na linha e na linha de cima) e um _test.go: acha, libera nas duas formas, ignora o teste.
func TestFontesELiberada(t *testing.T) {
	raiz := t.TempDir()
	escreve(t, raiz, "a/achada.go", "package a\nfunc f() { go g() }\n")
	escreve(t, raiz, "a/mesma.go", "package a\nfunc f() { go g() } //x:ok motivo\n")
	escreve(t, raiz, "b/acima.go", "package b\nfunc f() {\n\t//x:ok motivo\n\tgo g()\n}\n")
	escreve(t, raiz, "b/longe.go", "package b\n//x:ok motivo\nfunc f() {\n\tgo g()\n}\n")
	escreve(t, raiz, "b/outro_test.go", "package b\nfunc f() { go g() }\n")

	var achados []string
	fontes := Fontes(t, raiz, Opcoes{Comentarios: true})
	if len(fontes) != 4 {
		t.Fatalf("fontes = %d, queria 4 (sem o _test.go)", len(fontes))
	}
	for _, f := range fontes {
		ast.Inspect(f.Arquivo, func(n ast.Node) bool {
			if g, ok := n.(*ast.GoStmt); ok && !Liberada(f, g.Pos(), "//x:ok ") {
				achados = append(achados, f.Rel)
			}
			return true
		})
	}
	if got := strings.Join(achados, ","); got != "a/achada.go,b/longe.go" {
		t.Errorf("achados = %q, queria a/achada.go,b/longe.go", got)
	}
	if n := len(Fontes(t, raiz, Opcoes{Testes: true, SemParse: true})); n != 5 {
		t.Errorf("com testes = %d, queria 5", n)
	}
	if n := len(Fontes(t, raiz, Opcoes{Pastas: []string{"a"}})); n != 2 {
		t.Errorf("pasta a = %d, queria 2", n)
	}
	if n := len(Fontes(t, raiz, Opcoes{PularPrefixos: []string{"b/"}})); n != 2 {
		t.Errorf("sem b/ = %d, queria 2", n)
	}
	if n := len(Fontes(t, raiz, Opcoes{PularPastas: []string{"a"}})); n != 2 {
		t.Errorf("sem a direto = %d, queria 2", n)
	}
	p := Plantada(t, "x.go", "package x\nfunc f() { go g() } //x:ok motivo\n")
	if !Liberada(p, p.Arquivo.Decls[0].Pos(), "//x:ok ") {
		t.Error("fonte plantada: devia liberar na mesma linha")
	}
	f := fontes[0]
	if got := Achado(f, f.Arquivo.Decls[0].Pos(), "msg"); !strings.HasSuffix(got, "a/achada.go:2: msg") {
		t.Errorf("Achado = %q", got)
	}
}

// DUP-65: o marcador só libera com motivo; sem motivo, só com espaços ou longe do achado, não libera.
func TestLiberadaExigeMotivo(t *testing.T) {
	casos := []struct {
		nome, corpo string
		quer        bool
	}{
		{"com motivo na linha de cima", "func f() {\n\t//x:ok motivo real\n\tgo g()\n}", true},
		{"com motivo e espaço depois das barras", "func f() {\n\t// x:ok motivo real\n\tgo g()\n}", true},
		{"com motivo na mesma linha", "func f() {\n\tgo g() //x:ok motivo real\n}", true},
		{"sem motivo", "func f() {\n\t//x:ok\n\tgo g()\n}", false},
		{"sem motivo, com espaço no fim", "func f() {\n\t// x:ok \n\tgo g()\n}", false},
		{"motivo só com espaços", "func f() {\n\t//x:ok  \t \n\tgo g()\n}", false},
		{"duas linhas acima", "func f() {\n\t//x:ok motivo\n\n\tgo g()\n}", false},
		{"outro marcador com o mesmo começo", "func f() {\n\t//x:okay motivo\n\tgo g()\n}", false},
		{"marcador no meio do texto", "func f() {\n\t// veja //x:ok motivo\n\tgo g()\n}", false},
		{"dentro de string", "func f() {\n\ts := \"//x:ok motivo\"\n\tgo g()\n\t_ = s\n}", false},
	}
	for _, c := range casos {
		f := Plantada(t, "x.go", "package x\n"+c.corpo)
		var got bool
		ast.Inspect(f.Arquivo, func(n ast.Node) bool {
			if g, ok := n.(*ast.GoStmt); ok {
				got = Liberada(f, g.Pos(), "//x:ok ")
			}
			return true
		})
		if got != c.quer {
			t.Errorf("%s: Liberada = %v, queria %v", c.nome, got, c.quer)
		}
	}
	f := Plantada(t, "x.go", "package x\n//x:ok motivo\nvar a int\n// x:ok\nvar b int\nvar c int //x:ok   \n")
	if l := LinhasMarcadas(f.Fset, f.Arquivo, "x:ok"); len(l) != 1 || !l[2] {
		t.Errorf("LinhasMarcadas = %v, queria só a linha 2", l)
	}
	if n := len(SemMotivo(f.Fset, f.Arquivo, "x:ok")); n != 2 {
		t.Errorf("SemMotivo = %d, queria 2", n)
	}
}

// QUAL-11: NomeDoImport acha o nome local do import: sem import, simples, com apelido, `_`, `.` e o mesmo caminho duas vezes.
// QUAL-13: a regra do sufixo de versão do Go (`/vN`, N ≥ 2) sai do último elemento; `vault`, `v` e `v1` são nomes comuns.
func TestNomeDoImport(t *testing.T) {
	const huma = "github.com/danielgtaylor/huma/v2"
	casos := []struct {
		nome, imports, caminho, quer string
	}{
		{"sem import", "", "crypto/rand", ""},
		{"import simples", `import "crypto/rand"`, "crypto/rand", "rand"},
		{"com apelido", `import r "crypto/rand"`, "crypto/rand", "r"},
		{"import _", `import _ "crypto/rand"`, "crypto/rand", ""},
		{"import .", `import . "crypto/rand"`, "crypto/rand", ""},
		{"mesmo caminho duas vezes", "import (\n\tr \"crypto/rand\"\n\t\"crypto/rand\"\n)", "crypto/rand", "r"},
		{"sufixo /v2 sem apelido", `import "` + huma + `"`, huma, "huma"},
		{"sufixo /v10 sem apelido", `import "x/y/v10"`, "x/y/v10", "y"},
		{"sufixo /v2 com apelido", `import h "` + huma + `"`, huma, "h"},
		{"sufixo /v2 com _", `import _ "` + huma + `"`, huma, ""},
		{"sufixo /v2 com .", `import . "` + huma + `"`, huma, ""},
		{"vault não é versão", `import "github.com/hashicorp/vault"`, "github.com/hashicorp/vault", "vault"},
		{"vendas não é versão", `import "nitrous/api/internal/vendas"`, "nitrous/api/internal/vendas", "vendas"},
		{"só v não é versão", `import "gopkg.in/x/v"`, "gopkg.in/x/v", "v"},
		{"v sozinho", `import "v"`, "v", "v"},
		{"v1 não é sufixo do Go", `import "x/v1"`, "x/v1", "v1"},
		{"yaml.v3 fica como está (não é /vN)", `import "gopkg.in/yaml.v3"`, "gopkg.in/yaml.v3", "yaml.v3"},
	}
	for _, c := range casos {
		f := Plantada(t, "x.go", "package p\n"+c.imports+"\n")
		if got := NomeDoImport(f.Arquivo, c.caminho); got != c.quer {
			t.Errorf("%s: NomeDoImport = %q, queria %q", c.nome, got, c.quer)
		}
	}
}

// Comentário some (linha e bloco), string com «//» fica, e as quebras de linha e os deslocamentos não mudam.
func TestSemComentarios(t *testing.T) {
	src := "package x\n// func nz(\nvar a = \"//fica\" // sai\n/* sai\n tambem */ var b = `//fica` + \"x\"\n"
	got := string(SemComentarios([]byte(src)))
	want := "package x\n           \nvar a = \"//fica\"       \n      \n           var b = `//fica` + \"x\"\n"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if len(got) != len(src) {
		t.Errorf("tamanho mudou: %d -> %d", len(src), len(got))
	}
}
