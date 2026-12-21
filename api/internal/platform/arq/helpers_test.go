// Package arq reúne guardas de arquitetura: testes que leem o código-fonte
// (go/parser) e reprovam duplicação que já foi unificada.
package arq

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// Funções que já têm dono único: num.Nz, db.EscaparLike e slices.Contains.
var proibidas = map[string]string{
	"nz":          "use num.Nz (platform/num)",
	"escaparLike": "use db.EscaparLike (platform/db)",
	"escapaLike":  "use db.EscaparLike (platform/db)",
	"contem":      "use slices.Contains",
}

// Exceções justificadas, no formato «caminho relativo a api/:nome». Só entra aqui
// o que tem outra assinatura ou outro significado que o helper comum.
var excecoes = map[string]string{
	"internal/integracoes/service.go:nz": "nz[T]([]T) []T: normaliza lista, não é o nz(string) *string",
}

// Os dois donos podem definir o que os outros não podem.
// platform/busca é dono do escape de LIKE: db.EscaparLike delega a ele, porque busca não pode importar db (db importa busca).
var donos = []string{"internal/platform/num/", "internal/platform/db/", "internal/platform/busca/"}

// copiasDeHelpers devolve os achados («arquivo:linha: msg») de helper comum redefinido (função ou variável de topo com o nome
// de um dono único) e de escape de LIKE feito à mão no arquivo. excecoes está no formato «caminho:nome».
func copiasDeHelpers(src arqtest.Fonte, excecoes map[string]string) []string {
	var out []string
	avisa := func(nome string, pos token.Pos) {
		if dica, ok := proibidas[nome]; ok && excecoes[src.Rel+":"+nome] == "" {
			out = append(out, arqtest.Achado(src, pos, nome+" redefinido; "+dica))
		}
	}
	for _, dc := range src.Arquivo.Decls {
		switch x := dc.(type) {
		case *ast.FuncDecl:
			if x.Recv == nil {
				avisa(x.Name.Name, x.Pos())
			}
		case *ast.GenDecl:
			for _, sp := range x.Specs {
				if v, ok := sp.(*ast.ValueSpec); ok {
					for _, n := range v.Names {
						avisa(n.Name, n.Pos())
					}
				}
			}
		}
	}
	ast.Inspect(src.Arquivo, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && ehEscapeLike(c) {
			out = append(out, arqtest.Achado(src, c.Pos(), "escape de LIKE feito à mão; use db.EscaparLike (platform/db)"))
		}
		return true
	})
	return out
}

func TestSemCopiaDeHelpersComuns(t *testing.T) {
	raiz := filepath.Join("..", "..", "..")
	// inclui os _test.go, como antes: um helper copiado num teste também é cópia
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, Testes: true, PularPrefixos: donos}) {
		for _, a := range copiasDeHelpers(src, excecoes) {
			t.Error(a)
		}
	}
}

// ehEscapeLike reconhece strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).
func ehEscapeLike(c *ast.CallExpr) bool {
	if !arqtest.EhSeletor(c.Fun, "strings", "NewReplacer") || len(c.Args) != 6 {
		return false
	}
	want := []string{`\`, `\\`, `%`, `\%`, `_`, `\_`}
	for i, a := range c.Args {
		l, ok := a.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return false
		}
		if v, err := strconv.Unquote(l.Value); err != nil || v != want[i] {
			return false
		}
	}
	return true
}

// Leitor de CSV só existe em platform/planilha (DUP-18): quem precisa ler CSV chama planilha.LerCSV. Exceções, no formato
// «caminho relativo a api/», com o motivo (nenhuma hoje).
var excecoesCSVReader = map[string]string{}

// leitoresDeCSV devolve os achados de csv.NewReader no arquivo (a menos que esteja em excecoes, «caminho relativo a api/»).
func leitoresDeCSV(src arqtest.Fonte, excecoes map[string]string) []string {
	if excecoes[src.Rel] != "" {
		return nil
	}
	var out []string
	ast.Inspect(src.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if arqtest.EhSeletor(c.Fun, "csv", "NewReader") {
			out = append(out, arqtest.Achado(src, c.Pos(), "csv.NewReader fora de platform/planilha; use planilha.LerCSV"))
		}
		return true
	})
	return out
}

func TestSemLeitorDeCSVForaDePlanilha(t *testing.T) {
	raiz := filepath.Join("..", "..", "..")
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{Pastas: []string{"internal"}, PularPrefixos: []string{"internal/platform/planilha/"}}) {
		for _, a := range leitoresDeCSV(src, excecoesCSVReader) {
			t.Error(a)
		}
	}
}
