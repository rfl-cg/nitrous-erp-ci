package notasservico

import (
	"slices"
	"testing"
	"time"
)

// ROB-112: certificado A1 vencido há poucas horas precisa acusar «Certificado digital vencido».
func TestPendenciasCertificadoVencido(t *testing.T) {
	const msg = "Certificado digital vencido"
	agora := time.Now()
	casos := []struct {
		nome    string
		ate     time.Time
		acusa   bool
		emissor string
	}{
		{"vencido há 5 h", agora.Add(-5 * time.Hour), true, "nacional"},
		{"vencido há 40 dias", agora.Add(-40 * 24 * time.Hour), true, "nacional"},
		{"vence em 1 h", agora.Add(time.Hour), false, "nacional"},
		{"vence em 60 dias", agora.Add(60 * 24 * time.Hour), false, "nacional"},
		{"emissor simulado ignora o certificado", agora.Add(-5 * time.Hour), false, "simulado"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			cfg := ConfigNFSe{Emissor: c.emissor}
			got := slices.Contains(cfg.pendencias(true, c.ate), msg)
			if got != c.acusa {
				t.Fatalf("pendência %q presente = %v; quer %v", msg, got, c.acusa)
			}
		})
	}
}
