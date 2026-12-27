package cobranca

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// TEST-118: decEntre guarda os limites da régua de cobrança (multa 0 a 20, juros ao mês 0 a 30, teto de juros 0 a 1000).
func TestDecEntreLimitesDaRegua(t *testing.T) {
	for _, c := range []struct {
		nome, valor string
		min, max    int64
		padrao      string
		quer        string // valor lido, quando passa
		msg         string // mensagem do campo, quando recusa
	}{
		{"vazio usa o padrão", "", 0, 1000, "100", "100", ""},
		{"só espaços usa o padrão", "   ", 0, 1000, "100", "100", ""},
		{"vazio com padrão zero", "", 0, 20, "0", "0", ""},
		{"no mínimo", "0", 0, 20, "0", "0", ""},
		{"no máximo", "20", 0, 20, "0", "20", ""},
		{"dentro, com ponto", "2.5", 0, 20, "0", "2.5", ""},
		{"dentro, com vírgula", "1,5", 0, 30, "0", "1.5", ""},
		{"milhar brasileiro dentro do teto", "999,99", 0, 1000, "100", "999.99", ""},
		{"abaixo do mínimo", "-1", 0, 20, "0", "", "Informe um valor de 0 a 20."},
		{"um pouco acima do máximo", "20.0001", 0, 20, "0", "", "Informe um valor de 0 a 20."},
		{"acima do máximo", "31", 0, 30, "0", "", "Informe um valor de 0 a 30."},
		{"teto acima de 1000", "1.234,56", 0, 1000, "100", "", "Informe um valor de 0 a 1000."},
		{"padrão fora dos limites também recusa", "", 5, 10, "0", "", "Informe um valor de 5 a 10."},
		{"não é número", "abc", 0, 20, "0", "", "Número inválido."},
		{"não é número e o mínimo é maior que zero (a mensagem de número vale)", "abc", 1, 20, "0", "", "Número inválido."},
		{"casas demais", "1.23456", 0, 20, "0", "", "Número inválido."},
	} {
		f := apperr.Fields{}
		d := decEntre(f, "campo", c.valor, c.min, c.max, c.padrao)
		if c.msg == "" {
			if len(f) != 0 || d.String() != c.quer {
				t.Errorf("%s: decEntre(%q) = %s, erros %v; esperava %s sem erro", c.nome, c.valor, d, f, c.quer)
			}
			continue
		}
		if f["campo"] != c.msg || len(f) != 1 {
			t.Errorf("%s: decEntre(%q) = %s, erros %v; esperava só «%s»", c.nome, c.valor, d, f, c.msg)
		}
	}
}
