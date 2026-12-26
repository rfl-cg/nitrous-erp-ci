package fiscal

import (
	"testing"
	"time"
)

func TestSituacaoDoCertificado(t *testing.T) {
	ate := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	const dia = 24 * time.Hour
	casos := []struct {
		nome     string
		agora    time.Time
		situacao string
		dias     int
	}{
		{"faltando 31 dias", ate.Add(-31 * dia), "valido", 31},
		{"faltando 30 dias e 1 s", ate.Add(-30*dia - time.Second), "valido", 31},
		{"faltando 30 dias exatos", ate.Add(-30 * dia), "vencendo", 30},
		{"faltando 29 dias e 23 h", ate.Add(-29*dia - 23*time.Hour), "vencendo", 30},
		{"faltando 1 dia exato", ate.Add(-dia), "vencendo", 1},
		{"faltando 1 h", ate.Add(-time.Hour), "vencendo", 1},
		{"faltando 1 s", ate.Add(-time.Second), "vencendo", 1},
		{"instante do vencimento", ate, "vencido", 0},
		{"vencido há 1 s", ate.Add(time.Second), "vencido", 0},
		{"vencido há 5 h", ate.Add(5 * time.Hour), "vencido", 0},
		{"vencido há 1 dia", ate.Add(dia), "vencido", -1},
		{"vencido há 40 dias", ate.Add(40 * dia), "vencido", -40},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			sit, dias := SituacaoDoCertificado(ate, c.agora)
			if sit != c.situacao || dias != c.dias {
				t.Fatalf("SituacaoDoCertificado = (%q, %d); quer (%q, %d)", sit, dias, c.situacao, c.dias)
			}
		})
	}
}
