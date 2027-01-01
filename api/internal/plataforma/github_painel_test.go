package plataforma

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A falha de uma fonte mantém o último resultado bom, marca como indisponível e tenta de novo em 1 minuto.
func TestGitHubGuardadoMantemOUltimoBom(t *testing.T) {
	agora := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	relogio := func() time.Time { return agora }
	var g guardado[string]
	chamadas, falhar := 0, false
	ler := func() (string, GitHubLeitura) {
		return g.ler(context.Background(), relogio, 5*time.Minute, "teste", func(context.Context) (string, error) {
			chamadas++
			if falhar {
				return "", errors.New("fora do ar")
			}
			return "bom", nil
		})
	}
	v, l := ler()
	primeira := agora
	if v != "bom" || !l.Disponivel || !l.AtualizadoEm.Equal(primeira) {
		t.Fatalf("primeira: %q %+v", v, l)
	}
	agora = agora.Add(4 * time.Minute)
	if ler(); chamadas != 1 {
		t.Fatalf("dentro da validade não lê: %d", chamadas)
	}
	agora, falhar = agora.Add(2*time.Minute), true
	if v, l = ler(); v != "bom" || l.Disponivel || !l.AtualizadoEm.Equal(primeira) || chamadas != 2 {
		t.Fatalf("falha: %q %+v %d", v, l, chamadas)
	}
	agora = agora.Add(30 * time.Second)
	if ler(); chamadas != 2 {
		t.Fatalf("depois da falha espera 1 minuto: %d", chamadas)
	}
	agora, falhar = agora.Add(31*time.Second), false
	if v, l = ler(); !l.Disponivel || chamadas != 3 {
		t.Fatalf("volta: %q %+v %d", v, l, chamadas)
	}
}

func TestGitHubRodadaCompleta(t *testing.T) {
	for caminho, completa := range map[string]bool{".github/workflows/e2e-partes.yml": true, ".github/workflows/go-partes.yml@refs/heads/x": true,
		".github/workflows/ci.yml": true, ".github/workflows/e2e-foco.yml": false, ".github/workflows/checa-foco.yml": false, "": false} {
		if (rodadaJSON{Path: caminho}).completa() != completa {
			t.Fatalf("%q", caminho)
		}
	}
}
