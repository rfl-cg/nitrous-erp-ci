package itens

import (
	"slices"
	"testing"
)

// gestaoclick-63 (regra 11): sem tabela própria, a consulta e os parâmetros ficam exatamente como eram.
func TestPrecoNaLojaSemTabelaPropriaNaoMudaAConsulta(t *testing.T) {
	args := []any{1, "x"}
	expr, saida := PrecoNaLojaSQL(nil, "i.id", "i.valor_venda", args)
	if expr != "i.valor_venda" || !slices.Equal(saida, args) {
		t.Fatalf("sem tabela própria: %q %v", expr, saida)
	}
}
