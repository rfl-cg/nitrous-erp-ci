package concorrentes

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// ROB-148: o preço do encarte vale até o dia informado, inclusive. A validade chega como a coluna date (meia-noite em UTC).
func TestEncarteVencidoSoDepoisDoUltimoDia(t *testing.T) {
	dia := func(d int) *time.Time {
		v := time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC)
		return &v
	}
	// horários de Brasília do dia 10; o das 23:30 já é o dia 11 em UTC
	for _, agora := range []time.Time{
		time.Date(2026, time.March, 10, 0, 0, 0, 0, br.Fuso),
		time.Date(2026, time.March, 10, 12, 0, 0, 0, br.Fuso),
		time.Date(2026, time.March, 10, 23, 30, 0, 0, br.Fuso).UTC(),
	} {
		for _, caso := range []struct {
			nome    string
			ate     *time.Time
			vencido bool
		}{
			{"ontem", dia(9), true},
			{"hoje", dia(10), false},
			{"amanhã", dia(11), false},
			{"sem validade", nil, false},
		} {
			if got := encarteVencido(caso.ate, agora); got != caso.vencido {
				t.Errorf("%s às %s: vencido = %v, esperado %v", caso.nome, agora, got, caso.vencido)
			}
		}
	}
}
