package conector

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// ROB-33: a mensagem do canal cortada em 200 bytes não pode partir a letra acentuada no meio.
func TestMensagemRecusaCortaSemPartirRuna(t *testing.T) {
	casos := []struct {
		nome, msg, quer string
	}{
		{"199 ASCII e «ção» (o corte cai no meio do «ç»)", strings.Repeat("a", 199) + "ção", strings.Repeat("a", 199)},
		{"corte entre runas: igual ao corte antigo", strings.Repeat("a", 198) + "çã", strings.Repeat("a", 198) + "ç"},
		{"sem corte", "estoque insuficiente", "estoque insuficiente"},
	}
	for _, c := range casos {
		corpo, _ := json.Marshal(map[string]string{"message": c.msg})
		err := TraduzirStatus("Shopify", 422, corpo, nil, "message")
		regra, ok := err.(*ErrRegra)
		if !ok {
			t.Fatalf("%s: erro = %T, queria *ErrRegra", c.nome, err)
		}
		cortada, ok := strings.CutPrefix(regra.Msg, "A Shopify recusou: ")
		if !ok {
			t.Fatalf("%s: mensagem = %q", c.nome, regra.Msg)
		}
		if !utf8.ValidString(cortada) || len(cortada) > 200 {
			t.Errorf("%s: %d bytes, UTF-8 válido = %v", c.nome, len(cortada), utf8.ValidString(cortada))
		}
		if cortada != c.quer {
			t.Errorf("%s:\n got %q\nwant %q", c.nome, cortada, c.quer)
		}
	}
}
