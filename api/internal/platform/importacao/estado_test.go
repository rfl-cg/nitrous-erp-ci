package importacao

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func TestExigirMapeamento(t *testing.T) {
	casos := []struct {
		status string
		msg    string // vazio: sem erro
	}{
		{"mapeamento", ""},
		{"concluida", "Esta importação já foi concluída."},
		{"importando", "Esta importação está em andamento. Aguarde a conclusão."},
		{"erro", "Esta importação terminou com erro. Envie a planilha novamente."},
		{"", "Esta importação já foi concluída."},
		{"qualquer-coisa", "Esta importação já foi concluída."},
	}
	for _, c := range casos {
		err := ExigirMapeamento(c.status)
		if c.msg == "" {
			if err != nil {
				t.Errorf("%q: erro inesperado %v", c.status, err)
			}
			continue
		}
		e, ok := apperr.As(err)
		if !ok || e.Kind != apperr.KindConflict || e.Msg != c.msg {
			t.Errorf("%q: %v, quer conflito %q", c.status, err, c.msg)
		}
	}
}
