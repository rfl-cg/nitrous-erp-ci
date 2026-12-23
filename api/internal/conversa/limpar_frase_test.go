package conversa

import "testing"

// A tabela vale como prova de que limparFrase (usada por normalizar e preservar desde o DUP-246) devolve o mesmo texto
// do laço que existia em cada uma: caixa e acentos mantidos; vírgula/ponto fora de número viram espaço.
func TestLimparFraseMantemCaixaEAcento(t *testing.T) {
	casos := map[string]string{
		"":                                   "",
		"Adicione 2,5 kg de AÇÚCAR à lista!": "Adicione 2,5 kg de AÇÚCAR à lista ",
		"10% de desconto, em 3x/6x":          "10% de desconto  em 3x/6x",
		"a-b c.d 1.5,2":                      "a-b c d 1.5,2",
		",1 2, .3 4.":                        " 1 2   3 4 ",
		"Água\t(ÀS) 8h\n":                    "Água  ÀS  8h ",
	}
	for in, want := range casos {
		if got := limparFrase(in); got != want {
			t.Errorf("limparFrase(%q) = %q, queria %q", in, got, want)
		}
		if got := preservar(in); got != want {
			t.Errorf("preservar(%q) = %q, queria %q", in, got, want)
		}
	}
}
