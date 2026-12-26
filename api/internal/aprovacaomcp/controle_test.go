package aprovacaomcp

import (
	"strings"
	"testing"
)

// A pessoa lê cada linha numa só linha: valor com quebra de linha ou caractere de controle não pode quebrar a tela.
func TestSaidaSemQuebraDeLinha(t *testing.T) {
	raw := []byte(`{"obs":"linha1\nlinha2\r\n\u0000fim\u0007","t":["a\nb"],"campo\nfalso":"x"}`)
	var vistos []string
	for _, p := range achatar(raw) {
		vistos = append(vistos, p.valor)
	}
	for _, d := range Detalhes(raw, nil, nil) {
		vistos = append(vistos, d.Campo, d.Antes, d.Depois)
	}
	vistos = append(vistos, resumo(raw))
	for _, v := range vistos {
		if strings.ContainsAny(v, "\n\r\x00\x07") {
			t.Errorf("valor com quebra ou controle chegou à pessoa: %q", v)
		}
	}
}

// SEG-23: a justificativa do agente é gravada numa linha só (vai ao e-mail e ao sino), sem perder o texto.
func TestTextoDoAgenteSemQuebraDeLinha(t *testing.T) {
	got := textoDoAgente("\n O cliente\r\ndesistiu\u2028de novo\u0007\u202e \n")
	if got != "O cliente  desistiu de novo" {
		t.Fatalf("textoDoAgente=%q", got)
	}
	if got := textoDoAgente(strings.Repeat("a", 1200)); len([]rune(got)) > 1000 {
		t.Fatalf("passou de 1000 caracteres: %d", len([]rune(got)))
	}
	if textoDoAgente(" \n\t ") != "" {
		t.Fatal("só espaço e quebra deveria ficar vazio")
	}
}
