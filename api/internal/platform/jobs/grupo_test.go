package jobs

import (
	"context"
	"slices"
	"testing"
	"time"
)

func fechado() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

func TestGrupoTodasTerminam(t *testing.T) {
	var g Grupo
	tarde := make(chan struct{})
	g.Adicionar("a", fechado())
	g.Adicionar("b", tarde)
	g.Adicionar("c", fechado())
	time.AfterFunc(20*time.Millisecond, func() { close(tarde) })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if faltam := g.Aguardar(ctx); faltam != nil {
		t.Fatalf("esperava todas terminadas, faltam %v", faltam)
	}
}

func TestGrupoNomeiaAsQueNaoTerminam(t *testing.T) {
	var g Grupo
	presa1, presa2 := make(chan struct{}), make(chan struct{})
	g.Adicionar("a", fechado())
	g.Adicionar("presa-1", presa1)
	g.Adicionar("b", fechado())
	g.Adicionar("presa-2", presa2)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	inicio := time.Now()
	faltam := g.Aguardar(ctx)
	if !slices.Equal(faltam, []string{"presa-1", "presa-2"}) {
		t.Fatalf("esperava [presa-1 presa-2], vieram %v", faltam)
	}
	if d := time.Since(inicio); d > 2*time.Second {
		t.Fatalf("Aguardar passou do prazo: %v", d)
	}
}

func TestGrupoVazio(t *testing.T) {
	var g Grupo
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // nem o prazo vencido muda nada: não há o que esperar
	if faltam := g.Aguardar(ctx); faltam != nil {
		t.Fatalf("grupo vazio devolveu %v", faltam)
	}
}
