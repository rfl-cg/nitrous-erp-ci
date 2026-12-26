package num

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// aparaSemConferir é a forma das 4 cópias que o DUP-91 tirou (`estoque/xml.go` ×2, `itens/itens.go`, `vendas/campo.go` sem o `if`):
// apara sem olhar se há ponto. Fica só aqui, como referência da regra 11.
func aparaSemConferir(s string) string { return strings.TrimRight(strings.TrimRight(s, "0"), ".") }

func TestSemZeros(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"12.0000", "12"},
		{"0.5000", "0.5"},
		{"1.2300", "1.23"},
		{"-1.2300", "-1.23"},
		{"-1.50", "-1.5"},
		{"0.0000", "0"},
		{"100.0000", "100"},
		{"100.0", "100"},
		{"100", "100"}, // sem ponto: não apara (a cópia sem conferência devolvia «1»)
		{"10", "10"},
		{"0", "0"},
		{"", ""},
		{"1000.0010", "1000.001"},
	} {
		if got := SemZeros(c.in); got != c.want {
			t.Errorf("SemZeros(%q) = %q, quer %q", c.in, got, c.want)
		}
		// Regra 11: com ponto (o que o banco devolve de numeric(14,4)), a mesma saída das cópias antigas.
		if strings.Contains(c.in, ".") {
			if old := aparaSemConferir(c.in); old != c.want {
				t.Errorf("SemZeros(%q) = %q, a cópia antiga dava %q", c.in, c.want, old)
			}
		}
	}
	if aparaSemConferir("100") != "1" {
		t.Fatal("referência: a cópia sem conferência transformava «100» em «1»")
	}
}

// Exceções da guarda, com a contagem exata de aparas por arquivo e o motivo: completam as casas mínimas do leiaute depois de
// aparar (não devolvem o número sem zeros).
var aparaZerosPermitido = map[string]arqtest.Excecao{
	"contabilidade/sped/sped.go": {N: 1, Motivo: "Preco: 6 casas, sem zeros além de 2 (leiaute do H010)"},
	"fiscal/ibscbs/tributo.go":   {N: 1, Motivo: "FormatarPercentual: de 2 a 4 casas (#,##0.00##)"},
	"fiscal/sefaz/ibscbs_xml.go": {N: 1, Motivo: "AliquotaRTC: de 2 a 4 casas (TDec_0302_04RTC)"},
}

// aparasDeZeros acha as chamadas `<pacote>.TrimRight(x, "…0…")` (o corte de zeros à direita, com ou sem o ponto no mesmo literal).
func aparasDeZeros(f arqtest.Fonte) []token.Pos {
	var out []token.Pos
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "TrimRight" {
			return true
		}
		lit, ok := call.Args[1].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if v, err := strconv.Unquote(lit.Value); err == nil && strings.Contains(v, "0") {
			out = append(out, call.Pos())
		}
		return true
	})
	return out
}

// Guarda de arquitetura (DUP-91): ninguém apara zeros à direita na mão (`strings.TrimRight(s, "0")` e depois o ponto) fora daqui;
// use num.SemZeros (texto com ponto) ou br.Quantidade (com vírgula). A cópia sem conferir o ponto transformava «100» em «1».
func TestNinguemAparaZerosNaMao(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	achou := map[string]int{}
	achados := map[string][]string{}
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/num/"}}) {
		for _, p := range aparasDeZeros(f) {
			achou[f.Rel]++
			achados[f.Rel] = append(achados[f.Rel], arqtest.Achado(f, p, "apara zeros à direita na mão: use num.SemZeros ou br.Quantidade"))
		}
	}
	for _, rel := range arqtest.ConfereExcecoes(t, achou, aparaZerosPermitido) {
		for _, a := range achados[rel] {
			t.Error(a)
		}
	}
}

// Caso plantado: a guarda enxerga as formas do corte e não se confunde com outros TrimRight nem com o «0» fora do literal.
func TestGuardaDosZerosEnxergaOCasoPlantado(t *testing.T) {
	src := `package x

import (
	"bytes"
	"strings"
)

func a(s string) string { return strings.TrimRight(strings.TrimRight(s, "0"), ".") }
func b(s string) string {
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}
func c(s string) string { return strings.TrimRight(s, ".0") }
func d(b []byte) []byte { return bytes.TrimRight(b, "0") }
func e(s string) string { return strings.TrimRight(s, ` + "`0`" + `) }

func f(s string) string { return strings.TrimRight(s, " ") }
func g(s string) string { return strings.TrimLeft(s, "0") }
func h(s, z string) string { return strings.TrimRight(s, z) }
`
	f := arqtest.Plantada(t, "plantado.go", src)
	var linhas []int
	for _, p := range aparasDeZeros(f) {
		linhas = append(linhas, f.Fset.Position(p).Line)
	}
	want := []int{8, 10, 13, 14, 15}
	if len(linhas) != len(want) {
		t.Fatalf("a guarda achou as linhas %v, quer %v", linhas, want)
	}
	for i := range want {
		if linhas[i] != want[i] {
			t.Fatalf("a guarda achou as linhas %v, quer %v", linhas, want)
		}
	}
}
