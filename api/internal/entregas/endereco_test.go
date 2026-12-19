package entregas

import (
	"strings"
	"testing"
)

// DUP-75: a carga do dia usa o horário de Brasília, como o resto do pacote (br.Local()), e não outro fuso.
func TestCargaDoDiaSQLNoFusoDeBrasilia(t *testing.T) {
	s := cargaDoDiaSQL("$1")
	if strings.Contains(s, "America/Bahia") {
		t.Fatalf("fuso da Bahia na carga do dia: %s", s)
	}
	if n := strings.Count(s, "AT TIME ZONE 'America/Sao_Paulo'"); n != 3 {
		t.Fatalf("esperava 3 colunas no fuso de Brasília (criada, saída, parada concluída), achei %d: %s", n, s)
	}
	if n := strings.Count(s, "$1::date"); n != 3 {
		t.Fatalf("parâmetro do dia: %d usos em %s", n, s)
	}
}
