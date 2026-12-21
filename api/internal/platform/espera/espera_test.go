package espera

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDormir(t *testing.T) {
	canc, cancelar := context.WithCancel(context.Background())
	cancelar()
	casos := []struct {
		nome    string
		ctx     context.Context
		d       time.Duration
		wantErr error
	}{
		{"prazo cumprido", context.Background(), 5 * time.Millisecond, nil},
		{"zero", context.Background(), 0, nil},
		{"negativo", context.Background(), -time.Second, nil},
		{"zero com contexto cancelado", canc, 0, context.Canceled},
		{"cancelado antes do prazo", canc, time.Hour, context.Canceled},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ini := time.Now()
			err := Dormir(c.ctx, c.d)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("erro = %v, quer %v", err, c.wantErr)
			}
			if time.Since(ini) > time.Second {
				t.Fatalf("demorou %v", time.Since(ini))
			}
		})
	}
}

func TestDormirCancelaNoMeio(t *testing.T) {
	ctx, cancelar := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancelar() }() // espera:ok o teste do próprio Dormir: o cancelamento chega depois de um tempo real
	ini := time.Now()
	if err := Dormir(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("erro = %v", err)
	}
	if time.Since(ini) > time.Second {
		t.Fatal("não acordou com o cancelamento")
	}
}

func TestDormirPrazoEsperado(t *testing.T) {
	ini := time.Now()
	if err := Dormir(context.Background(), 30*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if time.Since(ini) < 30*time.Millisecond {
		t.Fatal("voltou antes do prazo")
	}
}
