package planilha

import (
	"fmt"
	"testing"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// Dourado do PDF da planilha (DUP-254): data de criação fixa, então o hash só muda se o PDF mudar.
func TestToPDFDourado(t *testing.T) {
	header := []string{"Código", "Descrição", "Valor", "Observação muito longa para cortar com reticências no cabeçalho"}
	var linhas [][]string
	for i := 0; i < 90; i++ {
		linhas = append(linhas, []string{fmt.Sprint(i), fmt.Sprintf("Produto ação %d com um nome razoavelmente comprido para cortar", i), fmt.Sprintf("%d,50", i), "ok"})
	}
	casos := []struct {
		nome, titulo, sub string
		linhas            [][]string
		hash              string
	}{
		{"varias-paginas", "Relatório de ação", "Período: 01/11 a 30/11", linhas, "6b6bc5132b50c40d6ccc2a621609cf39204b677ee8bc6629aaa41cce82aae54a"},
		{"vazio", "Sem dados", "", nil, "110599b0ded1bb5785810ecb4ed1d86968e046ae9f77598274feca257ee1e865"},
	}
	for _, c := range casos {
		b, err := ToPDF(c.titulo, c.sub, header, c.linhas)
		if err != nil {
			t.Fatal(err)
		}
		if got := pdfkittest.Hash(b); got != c.hash {
			t.Errorf("%s: sha256 = %s", c.nome, got)
		}
	}
}
