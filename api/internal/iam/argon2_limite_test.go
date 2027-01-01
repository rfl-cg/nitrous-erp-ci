package iam

import (
	"testing"

	"nitrous/api/internal/platform/config"
)

// SEG-29: LimiteArgon2 devolve o limite em vigor, para o teste que aperta o semáforo devolver o valor que achou (e não um 4 suposto).
func TestLimiteArgon2(t *testing.T) {
	anterior := LimiteArgon2()
	t.Cleanup(func() { LimitarArgon2(anterior) })

	LimitarArgon2(7)
	if got := LimiteArgon2(); got != 7 {
		t.Fatalf("LimitarArgon2(7): LimiteArgon2() = %d, quer 7", got)
	}
	LimitarArgon2(0)
	if got := LimiteArgon2(); got != config.Argon2SimultaneasPadrao {
		t.Fatalf("LimitarArgon2(0): LimiteArgon2() = %d, quer o padrão %d", got, config.Argon2SimultaneasPadrao)
	}
}

// A API sobe com NITROUS_ARGON2_SIMULTANEAS; com o valor diferente do padrão (aqui 2), apertar para 1 e soltar no Cleanup devolve 2.
func TestLimiteArgon2VoltaAoValorDoAmbiente(t *testing.T) {
	t.Setenv("NITROUS_ARGON2_SIMULTANEAS", "2")
	cfg := config.Load()
	if cfg.Argon2Simultaneas != 2 {
		t.Fatalf("config.Argon2Simultaneas = %d, quer 2", cfg.Argon2Simultaneas)
	}
	LimitarArgon2(cfg.Argon2Simultaneas)
	t.Cleanup(func() { LimitarArgon2(config.Argon2SimultaneasPadrao) })

	t.Run("aperta e devolve", func(t *testing.T) {
		anterior := LimiteArgon2()
		LimitarArgon2(1)
		t.Cleanup(func() { LimitarArgon2(anterior) })
		if got := LimiteArgon2(); got != 1 {
			t.Fatalf("apertado: LimiteArgon2() = %d, quer 1", got)
		}
	})
	if got := LimiteArgon2(); got != 2 {
		t.Fatalf("depois do Cleanup: LimiteArgon2() = %d, quer 2 (o do ambiente), não o padrão %d", got, config.Argon2SimultaneasPadrao)
	}
}
