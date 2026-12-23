package mercadopago

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// ROB-33: a mensagem da recusa do Mercado Pago é cortada em 300 bytes sem partir letra acentuada.
func TestMensagemDoMercadoPagoNaoPartaRuna(t *testing.T) {
	msg := strings.Repeat("a", 299) + "ção"
	corpo, _ := json.Marshal(map[string]string{"message": msg})
	got := mensagemDo(400, corpo)
	cortada := strings.TrimPrefix(got, "o Mercado Pago recusou o pedido: ")
	if !utf8.ValidString(cortada) {
		t.Fatalf("UTF-8 inválido: %q", cortada)
	}
	if len(cortada) > 300 {
		t.Errorf("%d bytes, queria até 300", len(cortada))
	}
	if cortada != strings.Repeat("a", 299) {
		t.Errorf("cortada = %q, queria 299 «a» (o «ç» saiu inteiro)", cortada)
	}
	// corte que cai entre runas: igual ao corte antigo (msg[:300])
	entre := strings.Repeat("a", 298) + "çã"
	corpo, _ = json.Marshal(map[string]string{"message": entre})
	if got := mensagemDo(400, corpo); got != "o Mercado Pago recusou o pedido: "+entre[:300] {
		t.Errorf("corte entre runas mudou: %q", got)
	}
}
