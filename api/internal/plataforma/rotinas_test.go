package plataforma

import (
	"context"
	"errors"
	"testing"
)

// Um gancho que falha ou entra em pânico termina sozinho, sem derrubar o processo.
func TestUmaVezNaoPropagaFalha(t *testing.T) {
	ctx := context.Background()
	rodou := 0
	<-juntar(ctx,
		umaVez(ctx, "erro", func(context.Context) error { rodou++; return errors.New("falhou") }),
		umaVez(ctx, "pânico", func(context.Context) error { panic("falhou") }))
	if rodou != 1 {
		t.Fatalf("rodou %d vezes", rodou)
	}
}
