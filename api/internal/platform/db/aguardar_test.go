package db

import (
	"context"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/db/dbtest"
)

func TestAguardar(t *testing.T) {
	t.Run("banco que não responde falha dentro do limite", func(t *testing.T) {
		ini := time.Now()
		err := Aguardar(context.Background(), "postgres://x:y@127.0.0.1:1/nada?sslmode=disable", 3*time.Second)
		if err == nil || !strings.Contains(err.Error(), "banco não respondeu") {
			t.Fatalf("esperava erro de espera, veio %v", err)
		}
		if d := time.Since(ini); d > 10*time.Second {
			t.Fatalf("passou do limite: %s", d)
		}
	})
	t.Run("endereço inválido falha na hora", func(t *testing.T) {
		if err := Aguardar(context.Background(), "://", time.Minute); err == nil {
			t.Fatal("esperava erro")
		}
	})
	t.Run("cancelar o contexto interrompe a espera", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		ini := time.Now()
		if err := Aguardar(ctx, "postgres://x:y@127.0.0.1:1/nada?sslmode=disable", time.Minute); err == nil {
			t.Fatal("esperava erro")
		}
		if d := time.Since(ini); d > 8*time.Second {
			t.Fatalf("não respeitou o contexto: %s", d)
		}
	})
	t.Run("banco de testes responde", func(t *testing.T) {
		url := dbtest.Exigir(t).App
		if err := Aguardar(context.Background(), url, 10*time.Second); err != nil {
			t.Fatal(err)
		}
	})
}
