package estoque

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// PERM-18b: o PDF do recall (nomes e contatos de clientes) traz a origem no rodapé e na marca d'água.
func TestRastroPDFComOrigem(t *testing.T) {
	quando := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	for origem, vezes := range map[string]int{"Ana Pers - Loja Exemplo": 2, "": 0} {
		b, err := rastroPDF(RastroLote{Codigo: "L1"}, quando, origem)
		if err != nil {
			t.Fatal(err)
		}
		p, err := pdfkittest.Paginas(b)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(strings.Join(p, "\n"), "Ana Pers - Loja Exemplo"); n != vezes {
			t.Fatalf("origem %q: apareceu %d vezes", origem, n)
		}
	}
}
