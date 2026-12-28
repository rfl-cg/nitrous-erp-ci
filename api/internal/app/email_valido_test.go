package app_test

import (
	"strings"
	"testing"
)

// DUP-100: o cadastro de pessoa valida o e-mail com texto.EmailValido: com nome na frente é recusado, o endereço puro grava
// normalizado (aparado e em minúsculas).
func TestPessoaEmailValido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja E-mail Válido")

	corpo := clientePF("52998224725", "Fulano Email", "Salvador")
	corpo["email"] = "Fulano <a@b.com>"
	r := c.do("POST", "/v1/clientes", corpo)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "E-mail inválido.") {
		t.Fatalf("mensagem do e-mail: %s", r.Body)
	}

	corpo["email"] = " A@B.com "
	r = c.do("POST", "/v1/clientes", corpo)
	expect(t, r, 201)
	if r.M()["email"] != "a@b.com" {
		t.Fatalf("e-mail gravado: %s", r.Body)
	}
}
