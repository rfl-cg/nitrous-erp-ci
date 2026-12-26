package estoque

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// TestObservacaoDaPrevisaoContaCaracteres: a observação da previsão de entrega tem 500 caracteres (ROB-118); a mensagem não muda.
func TestObservacaoDaPrevisaoContaCaracteres(t *testing.T) {
	for _, c := range []struct {
		nome  string
		texto string
		cabe  bool
	}{
		{"acentuada no limite", strings.Repeat("é", maxObservacaoPrevisao), true},
		{"acentuada +1", strings.Repeat("é", maxObservacaoPrevisao+1), false},
		{"ASCII no limite", strings.Repeat("e", maxObservacaoPrevisao), true},
		{"ASCII +1", strings.Repeat("e", maxObservacaoPrevisao+1), false},
	} {
		f := apperr.Fields{}
		if got := observacaoPrevisaoCabe(f, c.texto); got != c.cabe {
			t.Errorf("%s: cabe = %v, quer %v", c.nome, got, c.cabe)
		}
		if c.cabe && len(f) > 0 {
			t.Errorf("%s: não devia registrar erro: %v", c.nome, f)
		}
		if !c.cabe && f["observacao"] != "Use até 500 caracteres." {
			t.Errorf("%s: mensagem = %q", c.nome, f["observacao"])
		}
	}
}
