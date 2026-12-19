package marketing

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func TestRelogioSimuladoNaoVoltaEFicaNaJanela(t *testing.T) {
	casos := []struct {
		nome   string
		inicio time.Time
	}{
		{"madrugada", time.Date(2026, 11, 27, 2, 30, 0, 0, br.Local())},
		{"antes das 8h", time.Date(2026, 11, 27, 7, 59, 50, 0, br.Local())},
		{"de dia", time.Date(2026, 11, 27, 14, 0, 0, 0, br.Local())},
		{"perto das 20h", time.Date(2026, 11, 27, 19, 59, 50, 0, br.Local())},
		{"noite", time.Date(2026, 11, 27, 21, 0, 0, 0, br.Local())},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			var deslocamento time.Duration
			var anterior time.Time
			for i := range 3600 {
				var agora time.Time
				agora, deslocamento = relogioSimulado(c.inicio.Add(time.Duration(i)*time.Second), deslocamento)
				if h := agora.In(br.Local()).Hour(); h < 8 || h >= 20 {
					t.Fatalf("passo %d: %s fora da janela", i, agora.In(br.Local()))
				}
				if i > 0 && agora.Sub(anterior) < time.Second {
					t.Fatalf("passo %d: o relógio andou %s (de %s para %s)", i, agora.Sub(anterior), anterior.In(br.Local()), agora.In(br.Local()))
				}
				anterior = agora
			}
		})
	}
	if agora, d := relogioSimulado(casos[2].inicio, 0); !agora.Equal(casos[2].inicio) || d != 0 {
		t.Fatalf("de dia o relógio deve ser o real: %s, %s", agora, d)
	}
}
