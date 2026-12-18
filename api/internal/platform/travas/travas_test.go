package travas

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTravarUmPorVezEEntradaSome(t *testing.T) {
	var p PorChave
	var dentro, maior atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			libera, err := p.Travar(context.Background(), "a")
			if err != nil {
				t.Error(err)
				return
			}
			if n := dentro.Add(1); n > maior.Load() {
				maior.Store(n)
			}
			time.Sleep(time.Millisecond)
			dentro.Add(-1)
			libera()
		}()
	}
	wg.Wait()
	if maior.Load() != 1 {
		t.Fatalf("mais de um dentro da trava: %d", maior.Load())
	}
	if len(p.m) != 0 {
		t.Fatalf("entradas sobrando: %d", len(p.m))
	}
}

func TestTravarRespeitaContexto(t *testing.T) {
	var p PorChave
	libera, _ := p.Travar(context.Background(), "a")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := p.Travar(ctx, "a"); err == nil {
		t.Fatal("esperava erro de contexto")
	}
	libera()
	if len(p.m) != 0 {
		t.Fatalf("entradas sobrando: %d", len(p.m))
	}
}
