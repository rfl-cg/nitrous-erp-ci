package app_test

import (
	"net/http"
	"strings"
	"testing"
)

// SESSAO-CAMPO-2: o que o Modo vendedor manda em nome de um usuário não é feito com o token de outro.
func TestSessaoCampoDonoDeclarado(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Dono Campo A")
	b, _ := h.empresa("Dono Campo B")
	donoA := a.do("GET", "/v1/auth/me", nil).M()["user_id"].(string)

	criar := func(c *client, dono, nome string) resp {
		req, _ := http.NewRequest("POST", h.srv.URL+"/v1/clientes", strings.NewReader(`{"tipo_pessoa":"PF","nome":"`+nome+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.token)
		if dono != "" {
			req.Header.Set("X-Nitrous-Dono", dono)
		}
		return c.send(req)
	}
	expect(t, criar(b, donoA, "Cliente da A com a sessão da B"), 401)
	if total := b.do("GET", "/v1/clientes", nil).M()["total"].(float64); total != 0 {
		t.Fatalf("nada da empresa A pode ser criado na B, veio %v", total)
	}
	expect(t, criar(a, donoA, "Cliente da própria A"), 201)
	expect(t, criar(b, "", "Cliente sem o cabeçalho"), 201) // telefones com a versão anterior não mandam
}
