package aprovacaomcp

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// erro_execucao aparece na tela de aprovações: os campos saem em texto, em ordem, e não como o map[...] do Go.
func TestMensagemErroLevaOsCampos(t *testing.T) {
	got := mensagemErro(context.Background(), apperr.Invalid(map[string]string{"nome": "Informe o nome.", "cnpj": "CNPJ inválido."}))
	if quer := "Alguns campos precisam de correção. cnpj: CNPJ inválido. nome: Informe o nome."; got != quer {
		t.Errorf("com campos: %q", got)
	}
	if got := mensagemErro(context.Background(), apperr.Conflict("Já existe.")); got != "Já existe." {
		t.Errorf("sem campos: %q", got)
	}
}
