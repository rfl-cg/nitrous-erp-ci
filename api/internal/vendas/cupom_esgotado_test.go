package vendas

import (
	"errors"
	"fmt"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// ROB-54: reativar uma venda cancelada decide «o cupom esgotou?» pelo código do erro, não pela frase da mensagem.
func TestCupomEsgotadoPeloCodigo(t *testing.T) {
	casos := []struct {
		nome string
		err  error
		quer bool
	}{
		{"erro do cupom (mesma frase de itens/cupons.go)", apperr.InvalidCode(apperr.CodigoCupomEsgotado, map[string]string{"cupom_codigo": "O cupom X atingiu o limite de usos."}), true},
		{"frase mudada: o código basta", apperr.InvalidCode(apperr.CodigoCupomEsgotado, map[string]string{"cupom_codigo": "Cupom X sem usos disponíveis."}), true},
		{"embrulhado por quem repassa", fmt.Errorf("gastar cupom: %w", apperr.InvalidCode(apperr.CodigoCupomEsgotado, nil)), true},
		{"só a frase, sem código, não vale", apperr.Invalid(map[string]string{"cupom_codigo": "O cupom X atingiu o limite de usos."}), false},
		{"outro erro de domínio", apperr.NotFound("Cupom"), false},
		{"erro de infraestrutura", errors.New("conexão cortada"), false},
		{"sem erro", nil, false},
	}
	for _, c := range casos {
		if got := cupomEsgotado(c.err); got != c.quer {
			t.Errorf("%s: cupomEsgotado = %v, esperava %v", c.nome, got, c.quer)
		}
	}
}
