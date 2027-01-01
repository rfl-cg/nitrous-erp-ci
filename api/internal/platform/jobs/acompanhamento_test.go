package jobs_test

import (
	"context"
	"testing"
	"time"

	"nitrous/api/internal/platform/jobs"
)

type anotado struct{ chamadas chan string }

func (a anotado) Programada(_ context.Context, r jobs.Rotina) {
	a.chamadas <- "programada " + r.Rotulo
}
func (a anotado) Executada(_ context.Context, r jobs.Rotina) {
	select {
	case a.chamadas <- "executada " + r.Rotulo:
	default:
	}
}

// ALE-71A: a rotina periódica avisa o acompanhamento ao ser programada e a cada rodada.
func TestPeriodicaAvisaOAcompanhamento(t *testing.T) {
	a := anotado{make(chan string, 8)}
	ctx, cancelar := context.WithCancel(context.Background())
	fim := jobs.Periodica(jobs.ComAcompanhamento(ctx, a), jobs.Rotina{Rotulo: "teste", Intervalo: time.Millisecond},
		func(context.Context) error { return nil })
	for _, quer := range []string{"programada teste", "executada teste"} {
		select {
		case veio := <-a.chamadas:
			if veio != quer {
				t.Fatalf("veio %q, esperado %q", veio, quer)
			}
		case <-time.After(10 * time.Second): // espera:ok limite do teste para um sinal
			t.Fatalf("sem o aviso %q", quer)
		}
	}
	cancelar()
	<-fim
}

// ALE-71A: o laço próprio anuncia a rotina antes de rodar; a que trava na primeira rodada continua cobrada.
func TestAnunciarCobraARotinaTravada(t *testing.T) {
	a := anotado{make(chan string, 8)}
	ctx := jobs.ComAcompanhamento(context.Background(), a)
	r := jobs.Rotina{Rotulo: "travada", Intervalo: time.Minute}
	soltar, fim := make(chan struct{}), make(chan struct{})
	jobs.Go(ctx, "teste", func() {
		defer close(fim)
		jobs.Anunciar(ctx, r)
		_ = jobs.Acompanhada(ctx, r, func(context.Context) error { <-soltar; return nil })
	})
	select {
	case veio := <-a.chamadas:
		if veio != "programada travada" {
			t.Fatalf("veio %q", veio)
		}
	case <-time.After(10 * time.Second): // espera:ok limite do teste para um sinal
		t.Error("a rotina travada não foi anunciada")
	}
	close(soltar)
	<-fim
}
