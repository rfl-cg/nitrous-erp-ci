package vendas

import (
	"bytes"
	"testing"
)

// UX-20: o PDF que vai por WhatsApp mostra o valor unitário com as casas de Configurações › Gerais; com 2 casas, ou com valor que
// já cabe em 2, sai idêntico ao de sempre. Sem extrair o texto do PDF (comprimido), a prova é a comparação dos bytes (reprodutível: data fixa).
func TestPdfPedidoCasasDoValorUnitario(t *testing.T) {
	com := func(unit string, casas int32) []byte {
		p := pedidoHashTeste()
		p.Itens = []PedidoItem{itemHashTeste("A1", "3", unit, "1.00")}
		b, err := pdfPedido(p, "Empresa Teste", casas)
		if err != nil {
			t.Fatalf("pdfPedido: %v", err)
		}
		return b
	}
	if !bytes.Equal(com("0.3333", 2), com("0.3333", 2)) {
		t.Fatal("o PDF deveria ser reprodutível")
	}
	if bytes.Equal(com("0.3333", 2), com("0.3333", 4)) {
		t.Error("com 4 casas o unitário 0,3333 deveria sair diferente de «R$ 0,33»")
	}
	if !bytes.Equal(com("12.50", 2), com("12.50", 4)) {
		t.Error("12,50 cabe em 2 casas: o PDF não muda com 4 casas")
	}
}
