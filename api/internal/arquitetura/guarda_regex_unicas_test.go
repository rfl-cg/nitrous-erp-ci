package arquitetura

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-163: duas regras de segurança e de leitura têm uma cópia só.
//   - O identificador SQL `^[a-z_][a-z0-9_]*$`, que decide se um nome de tabela, coluna ou função entra concatenado numa
//     consulta, é compilado em platform/db (db.EhIdentificador). Fora dele, o mesmo literal reprova: um afrouxamento da regra
//     tem de valer para todos os chamadores.
//   - O telefone isolado é `br.TelefoneIsolado`, compilado em platform/br. `regexp.MustCompile(br.PadraoTelefoneIsolado)` fora
//     de lá reprova (a guarda de regex dentro de função, em arqtest, não enxerga constante de outro pacote).
//
// Exceção, na mesma linha ou na de cima: `//regex:ok motivo` (motivo não vazio). Os testes ficam de fora.
const (
	literalIdentificador = "^[a-z_][a-z0-9_]*$"
	padraoTelefone       = "PadraoTelefoneIsolado"
)

func TestArquiteturaRegexUnicas(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{
		Pastas:      []string{"internal", "cmd"},
		Comentarios: true,
	})
	var achados []string
	for _, f := range fontes {
		achados = append(achados, achadosRegexUnicas(f)...)
	}
	for _, a := range achados {
		t.Error(a)
	}
}

// achadosRegexUnicas devolve «arquivo:linha: msg» para cada cópia fora do dono (platform/db para o identificador, platform/br
// para o telefone) que não leva `//regex:ok motivo`, e para cada marcador sem motivo.
func achadosRegexUnicas(f arqtest.Fonte) []string {
	var out []string
	for _, pos := range arqtest.SemMotivo(f.Fset, f.Arquivo, "regex:ok") {
		out = append(out, arqtest.Achado(f, pos, "//regex:ok sem motivo: escreva por que a cópia fica (DUP-163)"))
	}
	donoIdentificador := strings.HasPrefix(f.Rel, "internal/platform/db/")
	donoTelefone := strings.HasPrefix(f.Rel, "internal/platform/br/")
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.BasicLit:
			if donoIdentificador || v.Kind != token.STRING {
				return true
			}
			if s, err := strconv.Unquote(v.Value); err == nil && s == literalIdentificador && !arqtest.Liberada(f, v.Pos(), "regex:ok") {
				out = append(out, arqtest.Achado(f, v.Pos(), "identificador SQL `"+literalIdentificador+"` fora de platform/db: use db.EhIdentificador (DUP-163)"))
			}
		case *ast.SelectorExpr:
			if donoTelefone || v.Sel.Name != padraoTelefone {
				return true
			}
			if !arqtest.Liberada(f, v.Pos(), "regex:ok") {
				out = append(out, arqtest.Achado(f, v.Pos(), "br."+padraoTelefone+" compilado fora de platform/br: use br.TelefoneIsolado (DUP-163)"))
			}
		}
		return true
	})
	return out
}

// TestGuardaDasRegexUnicasPegaCasos prova que a guarda reprova a cópia plantada e deixa passar o uso certo e a exceção justificada.
func TestGuardaDasRegexUnicasPegaCasos(t *testing.T) {
	casos := []struct {
		nome, rel, src string
		quer           int
	}{
		{"identificador em var de pacote", "internal/x/a.go", "package p\nimport \"regexp\"\nvar re = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)\n", 1},
		{"identificador em string normal", "internal/x/a.go", "package p\nvar s = \"^[a-z_][a-z0-9_]*$\"\n", 1},
		{"identificador dentro de função", "internal/x/a.go", "package p\nimport \"regexp\"\nfunc f(s string) bool {\n\treturn regexp.MustCompile(`^[a-z_][a-z0-9_]*$`).MatchString(s)\n}\n", 1},
		{"identificador no dono passa", "internal/platform/db/confere.go", "package db\nimport \"regexp\"\nvar re = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)\n", 0},
		{"identificador com exceção e motivo passa", "internal/x/a.go", "package p\nimport \"regexp\"\n//regex:ok nome de campo do JSON, não vai no SQL\nvar re = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)\n", 0},
		{"identificador com exceção sem motivo", "internal/x/a.go", "package p\nimport \"regexp\"\n//regex:ok\nvar re = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)\n", 2},
		{"outro padrão parecido passa", "internal/x/a.go", "package p\nimport \"regexp\"\nvar re = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)\n", 0},
		{"EhIdentificador passa", "internal/x/a.go", "package p\nfunc f(s string) bool { return db.EhIdentificador(s) }\n", 0},
		{"telefone compilado de novo", "internal/x/a.go", "package p\nimport (\n\t\"regexp\"\n\t\"x/br\"\n)\nvar re = regexp.MustCompile(br.PadraoTelefoneIsolado)\n", 1},
		{"telefone compilado dentro do dono passa", "internal/platform/br/telefone.go", "package br\nimport \"regexp\"\nvar T = regexp.MustCompile(PadraoTelefoneIsolado)\n", 0},
		{"telefone com exceção e motivo passa", "internal/x/a.go", "package p\nimport (\n\t\"regexp\"\n\t\"x/br\"\n)\nvar re = regexp.MustCompile(br.PadraoTelefoneIsolado) //regex:ok precisa de flag (?i) própria\n", 0},
		{"br.TelefoneIsolado passa", "internal/x/a.go", "package p\nfunc f(s string) bool { return br.TelefoneIsolado.MatchString(s) }\n", 0},
		{"PadraoTelefone sem âncora passa", "internal/x/a.go", "package p\nimport (\n\t\"regexp\"\n\t\"x/br\"\n)\nvar re = regexp.MustCompile(br.PadraoTelefone)\n", 0},
	}
	for _, c := range casos {
		f := arqtest.Plantada(t, c.rel, c.src)
		if got := achadosRegexUnicas(f); len(got) != c.quer {
			t.Errorf("%s: achados = %d, queria %d (%v)", c.nome, len(got), c.quer, got)
		}
	}
}
