package notasservico

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// TestValidarEntradaDoTomador (SEG-36): o texto do tomador acima do teto do cadastro volta como erro do campo; no teto exato cabe.
func TestValidarEntradaDoTomador(t *testing.T) {
	m := strings.Repeat
	f := apperr.Fields{}
	validarEntrada(NotaServicoInput{Tomador: &TomadorServico{Nome: m("n", 151), Logradouro: m("l", 121), Numero: m("9", 21), Complemento: m("c", 61),
		Bairro: m("b", 121), Cidade: m("ç", 121), Telefone: m("1", 31), Email: m("e", 255)}}, f)
	for _, campo := range []string{"nome", "logradouro", "numero", "complemento", "bairro", "cidade", "telefone", "email"} {
		if f["tomador."+campo] == "" {
			t.Errorf("faltou o erro de tomador.%s", campo)
		}
	}
	if len(f) != 8 {
		t.Errorf("%d erros, quer 8: %v", len(f), f)
	}
	f = apperr.Fields{}
	validarEntrada(NotaServicoInput{Tomador: &TomadorServico{Nome: m("n", 150), Logradouro: m("l", 120), Numero: m("9", 20), Complemento: m("c", 60),
		Bairro: m("b", 120), Cidade: m("ç", 120), Telefone: m("1", 30), Email: m("e", 254)}}, f)
	validarEntrada(NotaServicoInput{}, f)
	if len(f) != 0 {
		t.Errorf("o teto exato e a nota sem tomador não geram erro: %v", f)
	}
}
