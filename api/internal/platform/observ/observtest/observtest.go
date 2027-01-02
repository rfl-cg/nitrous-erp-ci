// Package observtest abre um observ de teste com um transporte falso do Sentry: guarda os eventos em memória e nunca envia nada pela rede.
package observtest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"

	"nitrous/api/internal/platform/observ"
)

// Transporte é o sentry.Transport falso. Seguro para uso concorrente (pânicos de fundo capturam de outra goroutine).
type Transporte struct {
	mu      sync.Mutex
	eventos []*sentry.Event
}

func (*Transporte) Configure(sentry.ClientOptions) {}
func (t *Transporte) SendEvent(e *sentry.Event) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.eventos = append(t.eventos, e)
}
func (*Transporte) Flush(time.Duration) bool              { return true }
func (*Transporte) FlushWithContext(context.Context) bool { return true }
func (*Transporte) Close()                                {}

// Eventos devolve uma cópia dos eventos recebidos até agora.
func (t *Transporte) Eventos() []*sentry.Event {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]*sentry.Event(nil), t.eventos...)
}

// Abrir abre um observ ligado ao transporte falso e o fecha no fim do teste. Use o.Contexto(ctx) para ligar o contexto.
func Abrir(t *testing.T) (*observ.Observ, *Transporte) {
	t.Helper()
	fake := &Transporte{}
	o, err := observ.AbrirComTransporte(t.Context(), "http://teste@127.0.0.1:1/1", fake)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := o.Fechar(); err != nil {
			t.Error(err)
		}
	})
	return o, fake
}
