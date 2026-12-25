package canais

import (
	"fmt"
	"testing"
	"time"

	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

// Dourado do PDF da lista de separação (DUP-254): a data de criação é a da lista, então o hash só muda se o PDF mudar.
func TestSeparacaoPDFDourado(t *testing.T) {
	l := ListaSeparacao{GeradaEm: time.Date(2026, 12, 1, 15, 4, 0, 0, time.UTC), TotalUnidades: 300, SemVinculo: 2}
	for i := 0; i < 70; i++ {
		l.Itens = append(l.Itens, ItemSeparacao{Codigo: fmt.Sprint("C", i), CodigoBarras: "789000000000", Nome: fmt.Sprintf("Produto ação %d com um nome comprido para cortar com reticências", i), Loja: fmt.Sprint("Loja ", i/40), Qtd: i + 1, Pacotes: 2, Vinculado: i%7 != 0})
	}
	for i := 0; i < 25; i++ {
		pk := PacoteSeparacao{Canal: "mercadolivre", ExtPedidoID: fmt.Sprint(2000000 + i), Comprador: "Comprador Ñ", Loja: "Loja 0"}
		if i%2 == 0 {
			pk.ExtPackID = fmt.Sprint(9000 + i)
		}
		for j := 0; j < 4; j++ {
			pk.Itens = append(pk.Itens, LinhaPacote{Codigo: fmt.Sprint("C", j), Nome: "Item ação do pacote", Qtd: j + 1})
		}
		l.Pacotes = append(l.Pacotes, pk)
	}
	b, err := separacaoPDF(l)
	if err != nil {
		t.Fatal(err)
	}
	if got := pdfkittest.Hash(b); got != "f9fb4f168254d88b7bb0d2a16c183f013902d0e08dbc73bb63a079ef3f3f2ec2" {
		t.Errorf("sha256 = %s", got)
	}
}
