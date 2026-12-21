package stone

import (
	"testing"

	"nitrous/api/internal/adquirentes"
)

// TEST-100: metodoDe traduz o AccountType (e, sem ele, o PaymentMethod) da Stone; o desconhecido devolve vazio.
func TestMetodoDe(t *testing.T) {
	for _, c := range []struct{ conta, meio, esperado string }{
		{"1", "", adquirentes.Debito}, {"3", "", adquirentes.Debito},
		{"2", "", adquirentes.Credito}, {"4", "", adquirentes.Credito},
		{"5", "", adquirentes.Voucher},
		{"10", "", adquirentes.Boleto},
		{" 2 ", "", adquirentes.Credito}, // apara
		{"", "pix", adquirentes.Pix}, {"", "PIX", adquirentes.Pix}, {"", " Pix ", adquirentes.Pix},
		{"", "boleto", adquirentes.Boleto},
		{"2", "pix", adquirentes.Credito}, // o tipo da conta vale mais que o meio
		{"", "", ""},
		{"0", "", ""}, {"99", "", ""}, // conta desconhecida
		{"", "cartao", ""}, {"7", "debito", ""}, // meio desconhecido: «debito» escrito não conta
	} {
		if got := metodoDe(c.conta, c.meio); got != c.esperado {
			t.Errorf("metodoDe(%q,%q) = %q, esperava %q", c.conta, c.meio, got, c.esperado)
		}
	}
}
