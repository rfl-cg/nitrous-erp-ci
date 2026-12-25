package relatorios

import (
	"testing"

	"nitrous/api/internal/platform/planilha"
)

// Todo título de relatório precisa virar um nome de aba que o Excel aceita.
func TestAbaXLSXAceitaQualquerTitulo(t *testing.T) {
	for _, titulo := range []string{"Despesas: Pareto", "Funil do CRM: conversão e tempo por etapa", `a/b\c?d*e[f]g`} {
		if _, err := planilha.ToXLSX(abaXLSX(titulo), []string{"A"}, [][]string{{"1"}}); err != nil {
			t.Errorf("%q: %v", titulo, err)
		}
	}
}
