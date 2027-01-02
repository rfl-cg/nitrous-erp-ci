package app_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"nitrous/api/internal/platform/jobs"
)

type anunciadas struct {
	mu     sync.Mutex
	vistas map[string]bool
	sinal  chan struct{}
}

func (a *anunciadas) Programada(_ context.Context, r jobs.Rotina) {
	a.mu.Lock()
	a.vistas[r.Rotulo] = true
	a.mu.Unlock()
	select {
	case a.sinal <- struct{}{}:
	default:
	}
}
func (a *anunciadas) Executada(context.Context, jobs.Rotina) {}

func (a *anunciadas) faltam(rotulos []string) (out []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range rotulos {
		if !a.vistas[r] {
			out = append(out, r)
		}
	}
	return out
}

// ALE-71A: as rotinas de mensagens têm laço próprio e também são cobradas.
func TestMensageriaAnunciaAsTarefas(t *testing.T) {
	h := setup(t)
	a := &anunciadas{vistas: map[string]bool{}, sinal: make(chan struct{}, 1)}
	ctx, cancelar := context.WithCancel(context.Background())
	fim := h.app.Mensageria.Iniciar(jobs.ComAcompanhamento(ctx, a))
	defer func() { cancelar(); <-fim }()
	querem := []string{"mensageria: envio", "mensageria: limpeza", "mensageria: arquivos por baixar"}
	prazo := time.After(10 * time.Second) // espera:ok limite do teste para um sinal
	for len(a.faltam(querem)) > 0 {
		select {
		case <-a.sinal:
		case <-prazo:
			t.Fatalf("rotinas sem anúncio: %v", a.faltam(querem))
		}
	}
}
