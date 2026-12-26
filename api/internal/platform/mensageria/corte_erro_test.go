package mensageria

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// ROB-33: a coluna erro da fila (160 bytes) não pode gravar UTF-8 partido: o Postgres recusa o UPDATE.
func TestErroSeguroNaoPartaRuna(t *testing.T) {
	// espaços separam as palavras (Mascarar não troca o trecho por ***); «falha_no_envio: » tem 16 bytes
	base := strings.Repeat("oi ", 40) + strings.Repeat("x", 10) + " "
	casos := []struct {
		nome, seguro, quer string
	}{
		// 16 + 131 + 12 = 159 bytes antes do «ç» (bytes 160 e 161): o corte em 160 cai no meio e recua para 159
		{"corte no meio do «ç»", base + strings.Repeat("x", 12) + "ção", "falha_no_envio: " + base + strings.Repeat("x", 12)},
		// 16 + 131 + 11 = 158 bytes, «ç» nos bytes 159 e 160: o corte cai entre runas e sai igual ao corte antigo
		{"corte entre runas", base + strings.Repeat("x", 11) + "ção", "falha_no_envio: " + base + strings.Repeat("x", 11) + "ç"},
		// sem corte (cabe em 160 bytes): sai igual ao de antes
		{"sem corte", "erro comum de envio", "falha_no_envio: erro comum de envio"},
	}
	for _, c := range casos {
		got := ErroSeguro(ErroProvedor{Codigo: "falha_no_envio", Seguro: c.seguro})
		if !utf8.ValidString(got) || len(got) > 160 {
			t.Errorf("%s: %d bytes, UTF-8 válido = %v: %q", c.nome, len(got), utf8.ValidString(got), got)
		}
		if got != c.quer {
			t.Errorf("%s:\n got %q\nwant %q", c.nome, got, c.quer)
		}
	}
}
