package aprovacaomcp

import (
	"errors"
	"testing"
)

func TestDesfecho(t *testing.T) {
	for _, x := range []struct {
		falhou               bool
		motivo, titulo, deta string
	}{
		{false, "sobra", "Aprovado e executado: Excluir produto", ""},
		{true, "O produto tem vendas.", "Aprovado, mas não executou: Excluir produto", "O produto tem vendas."},
		{true, msgInterrompida, "Aprovado, mas a execução foi interrompida: Excluir produto", msgInterrompida},
	} {
		if c, d := Desfecho("Excluir produto", x.falhou, x.motivo); c != x.titulo || d != x.deta {
			t.Errorf("falhou=%v %q: %q / %q", x.falhou, x.motivo, c, d)
		}
	}
}

// O erro que não é do produto não aparece na tela nem nos avisos.
func TestMensagemErroNaoLevaErroInterno(t *testing.T) {
	if got := mensagemErro(errors.New(`ERROR: duplicate key value violates unique constraint "x" (SQLSTATE 23505)`)); got != msgErroInterno {
		t.Errorf("erro interno: %q", got)
	}
}
