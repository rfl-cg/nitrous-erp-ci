package relatorios

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

// ROB-74: o filtro de id que não é id vira 422 no campo, sem pânico e sem o id zero (que o confere responderia «inexistente»).
func TestIdFiltro(t *testing.T) {
	bom := uuid.New()
	id, err := idFiltro("vendedor_id", bom.String())
	if err != nil || id != bom {
		t.Fatalf("id válido: %v %v", id, err)
	}
	for _, ruim := range []string{"abc", "1234", " ", "00000000-0000"} {
		id, err := idFiltro("cliente_id", ruim)
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.KindInvalid || e.Fields["cliente_id"] == "" || id != uuid.Nil {
			t.Errorf("%q: esperado 422 em cliente_id, veio %v %v", ruim, id, err)
		}
	}
}
