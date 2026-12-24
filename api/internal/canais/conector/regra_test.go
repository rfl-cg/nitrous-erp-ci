package conector

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestRegraLeOErroDoCanalEmbrulhadoOuNao(t *testing.T) {
	direto := &ErrRegra{Codigo: "nao_encontrado", Msg: "Não achei."}
	casos := []struct {
		nome string
		err  error
		ok   bool
	}{
		{"direto", direto, true},
		{"embrulhado com %w", fmt.Errorf("ler envio: %w", direto), true},
		{"embrulhado duas vezes", fmt.Errorf("a: %w", fmt.Errorf("b: %w", direto)), true},
		{"junção", errors.Join(errors.New("outro"), direto), true},
		{"ErrLimite", &ErrLimite{Espera: time.Second}, false},
		{"ErrAutenticacao", &ErrAutenticacao{Codigo: "x", Msg: "y"}, false},
		{"erro comum", errors.New("falhou"), false},
		{"nil", nil, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			r, ok := Regra(c.err)
			if ok != c.ok {
				t.Fatalf("Regra(%v) ok = %v, esperava %v", c.err, ok, c.ok)
			}
			if ok && r != direto {
				t.Fatalf("Regra devolveu %v, esperava o mesmo ErrRegra", r)
			}
			if !ok && r != nil {
				t.Fatalf("sem regra, esperava nil, veio %v", r)
			}
		})
	}
}
