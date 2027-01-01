package eventos

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestAdiarEReconhecidoMesmoEmbrulhado(t *testing.T) {
	ate := time.Date(2030, 1, 2, 8, 0, 0, 0, time.UTC)
	var a Adiamento
	if !errors.As(fmt.Errorf("consumidor: %w", Adiar(ate)), &a) || !a.Ate.Equal(ate) {
		t.Fatalf("adiamento: %+v", a)
	}
}
