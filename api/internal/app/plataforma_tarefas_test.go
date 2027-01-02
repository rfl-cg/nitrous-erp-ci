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
	feitas map[string]bool        // opcional: rotinas que já concluíram uma rodada
	dados  map[string]jobs.Rotina // opcional: a rotina como foi anunciada
}

func (a *anunciadas) Programada(_ context.Context, r jobs.Rotina) {
	a.mu.Lock()
	a.vistas[r.Rotulo] = true
	if a.dados != nil {
		a.dados[r.Rotulo] = r
	}
	a.mu.Unlock()
	a.avisar()
}

func (a *anunciadas) avisar() {
	select {
	case a.sinal <- struct{}{}:
	default:
	}
}
func (a *anunciadas) Executada(_ context.Context, r jobs.Rotina) {
	a.mu.Lock()
	if a.feitas != nil {
		a.feitas[r.Rotulo] = true
	}
	a.mu.Unlock()
	a.avisar()
}

// esperar aguarda o anúncio das rotinas «programadas» e uma rodada concluída das «executadas».
func (a *anunciadas) esperar(t *testing.T, programadas, executadas []string) {
	t.Helper()
	prazo := time.After(30 * time.Second) // espera:ok limite do teste para um sinal
	for {
		semAnuncio := a.faltam(programadas)
		var semRodada []string
		a.mu.Lock()
		for _, r := range executadas {
			if !a.feitas[r] {
				semRodada = append(semRodada, r)
			}
		}
		a.mu.Unlock()
		if len(semAnuncio)+len(semRodada) == 0 {
			return
		}
		select {
		case <-a.sinal:
		case <-prazo:
			t.Fatalf("rotinas sem anúncio: %v; sem rodada: %v", semAnuncio, semRodada)
		}
	}
}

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
