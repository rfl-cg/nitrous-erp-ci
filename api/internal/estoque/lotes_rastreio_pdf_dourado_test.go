package estoque

import (
	"fmt"
	"testing"
	"time"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// Dourado do PDF dos clientes do lote (DUP-254): a hora de geração vem de fora e a data de criação é fixa, então o hash só muda
// se o PDF mudar.
func TestRastroPDFDourado(t *testing.T) {
	agora := time.Date(2026, 12, 1, 15, 4, 0, 0, time.UTC)
	r := RastroLote{Codigo: "L-001", ItemNome: "Produto Ação", ItemCodigo: "P01"}
	casos := []struct {
		nome   string
		linhas int
		hash   string
	}{{"varias-paginas", 80, "b7bcda7302e5f8a7578d54999c688c10eafd7a4e0a3e4955c5405fbe659082bd"}, {"vazio", 0, "f809ef0cededcff7be9b9084cceb8ba9e7cb46f07e5bb2f0f3223daf9873cb96"}}
	for _, c := range casos {
		r.Clientes = nil
		for i := 0; i < c.linhas; i++ {
			r.Clientes = append(r.Clientes, RastroCliente{Nome: fmt.Sprintf("Cliente número %d com um nome bem comprido para cortar", i), Telefone: "11999990000", Email: fmt.Sprintf("cliente%d@nitrous.test", i), Venda: int64(i), Data: "2026-11-20", LojaNome: "Loja Matriz da Avenida", Comprou: "3", Devolveu: "1", ComCliente: "2"})
		}
		b, err := rastroPDF(r, agora, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := pdfkittest.Hash(b); got != c.hash {
			t.Errorf("%s: sha256 = %s", c.nome, got)
		}
	}
}
