package arqtest

import (
	"go/ast"
	"path/filepath"
	"strings"
	"testing"
)

// fpdfNovo devolve «arquivo:linha: msg» para cada `fpdf.New(` e `fpdf.NewCustom(` de f (DUP-254). Todo PDF do produto nasce de
// pdfkit.Nova ou pdfkit.NovaA4, que já trazem o tradutor cp1252, as margens, a quebra automática e a ordem fixa do catálogo; montar o
// fpdf à mão de novo é repetir tudo isso (e esquecer um pedaço: a ordem do catálogo, por exemplo, deixa o mesmo PDF com bytes
// diferentes a cada geração). O nome local vem do import (`fpdf "github.com/go-pdf/fpdf"` ou o apelido); arquivo que não importa o
// pacote não tem o que achar.
func fpdfNovo(f Fonte) []string {
	nome := NomeDoImport(f.Arquivo, "github.com/go-pdf/fpdf")
	if nome == "" {
		return nil
	}
	var achados []string
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "New" && sel.Sel.Name != "NewCustom") {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == nome {
			achados = append(achados, Achado(f, c.Pos(), "fpdf."+sel.Sel.Name+" fora de platform/pdfkit: use pdfkit.Nova (ou pdfkit.NovaA4) (DUP-254)"))
		}
		return true
	})
	return achados
}

// TestNinguemCriaOFpdfFora reprova `fpdf.New(` fora de platform/pdfkit (DUP-254). Teto zero e sem exceção: os cinco PDFs que
// montavam o fpdf à mão (recibo e fatura, planilha, clientes do lote, lista de separação e resumo do contador) usam pdfkit.Nova, e o
// DANFE e o DANFSe, pdfkit.NovaA4. Vale também para arquivos de teste.
func TestNinguemCriaOFpdfFora(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range Fontes(t, raiz, Opcoes{Testes: true}) {
		if strings.HasPrefix(f.Rel, "platform/pdfkit/") {
			continue
		}
		for _, m := range fpdfNovo(f) {
			t.Error(m)
		}
	}
}

func TestGuardaDoFpdfNovoReconhece(t *testing.T) {
	const imp = "package x\nimport \"github.com/go-pdf/fpdf\"\n"
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"fpdf.New", imp + "func f() { p := fpdf.New(\"P\", \"mm\", \"A4\", \"\"); _ = p }\n", 1},
		{"fpdf.NewCustom", imp + "func f() { p := fpdf.NewCustom(nil); _ = p }\n", 1},
		{"com apelido", "package x\nimport pdf \"github.com/go-pdf/fpdf\"\nfunc f() { _ = pdf.New(\"L\", \"mm\", \"A4\", \"\") }\n", 1},
		{"duas chamadas", imp + "func f() { _ = fpdf.New(\"P\", \"mm\", \"A4\", \"\"); _ = fpdf.New(\"L\", \"mm\", \"A4\", \"\") }\n", 2},
		{"tipo do fpdf passa", imp + "func f(p *fpdf.Fpdf) { _ = p }\n", 0},
		{"outro pacote com New passa", "package x\nimport \"errors\"\nfunc f() { _ = errors.New(\"x\") }\n", 0},
		{"nome fpdf de outro pacote passa", "package x\nfunc f(fpdf T) { _ = fpdf.New(1) }\n", 0},
		{"só em comentário", imp + "// fpdf.New(\"P\", \"mm\", \"A4\", \"\")\nvar _ fpdf.Fpdf\n", 0},
	}
	for _, c := range casos {
		if got := fpdfNovo(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}
