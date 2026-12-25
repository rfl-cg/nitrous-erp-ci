package planilha

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// PERM-18b: com origem, o nome sai no rodapé e de novo na marca d'água de cada página; sem origem, nada de marca.
func TestPDFComOrigemMarcaTodasAsPaginas(t *testing.T) {
	linhas := make([][]string, 80) // mais de uma página
	for i := range linhas {
		linhas[i] = []string{"Cliente"}
	}
	paginas := func(origem string) []string {
		t.Helper()
		b, err := PDFComOrigem("Relatório", "", []string{"Nome"}, linhas, origem)
		if err != nil {
			t.Fatal(err)
		}
		p, err := pdfkittest.Paginas(b)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	marcado := paginas("Ana Pers - Loja Exemplo")
	if len(marcado) < 2 {
		t.Fatalf("esperava mais de uma página, veio %d", len(marcado))
	}
	for i, p := range marcado {
		if strings.Count(p, "Ana Pers - Loja Exemplo") != 2 {
			t.Fatalf("página %d sem rodapé e marca: %s", i+1, p)
		}
	}
	for _, p := range paginas("") {
		if strings.Contains(p, "Ana Pers") || strings.Contains(p, " cm\n") {
			t.Fatalf("sem origem não há marca nem rotação: %s", p)
		}
	}
}
