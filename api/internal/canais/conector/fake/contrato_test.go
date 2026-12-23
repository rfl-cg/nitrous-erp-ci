package fake_test

import (
	"testing"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/contrato"
	"nitrous/api/internal/canais/conector/fake"
)

// O conector falso cumpre o contrato que o Mercado Livre e a Shopee também vão cumprir.
func TestContratoConectorFalso(t *testing.T) {
	contrato.Suite(t, func(t *testing.T) (conector.Conector, contrato.Mundo) {
		m := fake.NovoMundo()
		return fake.NovoConector(m.Servidor, nil), m
	})
}
