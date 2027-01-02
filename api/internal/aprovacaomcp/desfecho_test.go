package aprovacaomcp

import (
	"context"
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
	if got := mensagemErro(context.Background(), errors.New(`ERROR: duplicate key value violates unique constraint "x" (SQLSTATE 23505)`)); got != msgErroInterno {
		t.Errorf("erro interno: %q", got)
	}
}

// Com a segunda aprovação pendente ninguém diz «Aprovado».
func TestDesfechoDoVoto(t *testing.T) {
	if got := DesfechoDoVoto("Venda 7", "pendente"); got != "Seu voto foi registrado. Ainda falta outra aprovação: Venda 7." {
		t.Errorf("pendente: %q", got)
	}
	if got := DesfechoDoVoto("Venda 7", "aprovada"); got != "Aprovado: Venda 7." {
		t.Errorf("aprovada: %q", got)
	}
}

func TestDesfechoNaTela(t *testing.T) {
	for _, x := range []struct{ estado, motivo, quer string }{
		{"falhou", msgInterrompida, "Aprovado, mas a execução foi interrompida"},
		{"falhou", "Estoque insuficiente.", ""},
		{"aprovada", "", ""},
	} {
		if tem := desfechoNaTela(x.estado, x.motivo); tem != x.quer {
			t.Errorf("%s %q: %q", x.estado, x.motivo, tem)
		}
	}
}
