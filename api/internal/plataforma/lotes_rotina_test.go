package plataforma

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestInsistirNoRegistroDaPublicacao(t *testing.T) {
	falha := errors.New("banco indisponível")
	vezes := 0
	ate := func(certa int) func(context.Context) error {
		vezes = 0
		return func(context.Context) error {
			if vezes++; vezes < certa {
				return falha
			}
			return nil
		}
	}
	curtas := []time.Duration{time.Millisecond, time.Millisecond}
	if err := insistir(context.Background(), curtas, ate(3)); err != nil || vezes != 3 {
		t.Fatalf("na terceira: %v (%d)", err, vezes)
	}
	if err := insistir(context.Background(), curtas, ate(9)); !errors.Is(err, falha) || vezes != 3 {
		t.Fatalf("desiste: %v (%d)", err, vezes)
	}
	encerrado, cancelar := context.WithCancel(context.Background())
	cancelar()
	if err := insistir(encerrado, []time.Duration{time.Hour}, ate(9)); !errors.Is(err, falha) || vezes != 1 {
		t.Fatalf("processo encerrando: %v (%d)", err, vezes)
	}
}
