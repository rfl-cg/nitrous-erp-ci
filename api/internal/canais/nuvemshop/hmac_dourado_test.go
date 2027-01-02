package nuvemshop_test

import (
	"strings"
	"testing"

	"nitrous/api/internal/canais/nuvemshop"
)

// DUP-257: a assinatura do aviso (hexadecimal do corpo bruto) não pode mudar com a troca pelo helper comum.
func TestAssinaturaAvisoDourada(t *testing.T) {
	const quer = "ba68df2700244b8eb17e7d75495d400c19e5451ca1e76ae80e4fe9e5540f6401"
	if got := nuvemshop.AssinaturaAviso("chave-fixa-dourada", []byte(`{"a":1}`)); got != quer {
		t.Fatalf("AssinaturaAviso = %s, queria %s", got, quer)
	}
	if strings.ToLower(quer) != quer {
		t.Fatal("o hexadecimal é minúsculo")
	}
}
