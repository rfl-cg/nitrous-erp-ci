package texto

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// reBOMLiteral casa o BOM do UTF-8 escrito à mão: "\xEF\xBB\xBF" (qualquer caixa), 0xEF, 0xBB, 0xBF, "\uFEFF", "\U0000FEFF"
// ou o próprio caractere U+FEFF no fonte.
var reBOMLiteral = regexp.MustCompile(`(?i)\\x(ef)\\x(bb)\\x(bf)|0x(ef),\s*0x(bb),\s*0x(bf)|\\u(feff)|\\u0000(feff)|\x{FEFF}`)

// bomPermitidas lista os arquivos (fora de platform/texto e platform/planilha) que podem ter o literal, com o motivo.
// Hoje nenhum: leitura é texto.SemBOM/SemBOMBytes, escrita é planilha.EscritorCSV.
var bomPermitidas = map[string]string{}

// TestBOMSoNoPacoteComum reprova o BOM em literal fora de platform/texto e platform/planilha (DUP-47): quem lê usa
// texto.SemBOM ou texto.SemBOMBytes, e quem exporta CSV usa planilha.EscritorCSV. Os testes ficam de fora (conferem os bytes).
func TestBOMSoNoPacoteComum(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, msg := range guardaBOM(t, raiz) {
		t.Error(msg)
	}
}

func guardaBOM(t testing.TB, raiz string) []string {
	var erros []string
	achou := map[string]bool{}
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/texto/", "platform/planilha/"}, SemParse: true}) {
		if !reBOMLiteral.Match(src.Texto) {
			continue
		}
		achou[src.Rel] = true
		if _, ok := bomPermitidas[src.Rel]; !ok {
			erros = append(erros, src.Rel+": BOM em literal: leia com texto.SemBOM/SemBOMBytes e exporte CSV com planilha.EscritorCSV (ou justifique em bomPermitidas)")
		}
	}
	for rel := range bomPermitidas {
		if !achou[rel] {
			erros = append(erros, rel+": a exceção deixou de ser usada; tire-a de bomPermitidas")
		}
	}
	return erros
}

// TestGuardaDoBOMPegaLiteral prova que a guarda funciona: um fonte plantado com cada forma do literal é reprovado.
func TestGuardaDoBOMPegaLiteral(t *testing.T) {
	formas := []string{
		`x := "\xEF\xBB\xBF"`, `x := "\xef\xbb\xbf"`, `x := []byte{0xEF, 0xBB, 0xBF}`, `x := "\uFEFF"`, `x := "\U0000FEFF"`, "x := \"\uFEFF\"",
	}
	for _, f := range formas {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "pkg", "a.go"), []byte("package pkg\nfunc f() { "+f+" }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if erros := guardaBOM(t, dir); len(erros) != 1 {
			t.Errorf("%s: esperava 1 reprovação, veio %v", f, erros)
		}
	}
	// o texto comum e o pacote planilha ficam de fora; fonte sem BOM passa
	dir := t.TempDir()
	for _, rel := range []string{"platform/texto/x.go", "platform/planilha/y.go", "pkg/limpo.go"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("package p\nvar a = \"\\xEF\\xBB\\xBF\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "pkg", "limpo.go"), []byte("package p\n"), 0o644)
	if erros := guardaBOM(t, dir); len(erros) != 0 {
		t.Errorf("não esperava reprovação: %v", erros)
	}
}
