package app_test

import (
	"strings"
	"testing"
)

// ROB-74: o `loja_id` da carteira em risco passa por perms.ParseLojaFiltro. Texto que não é id é 422 em `loja_id`
// («Informe o id da loja.»), sem ir ao banco; antes quem recusava era o Postgres (22P02) e qualquer erro de banco
// virava 422 «Id inválido.». Vazio, `todas` e a loja da empresa seguem 200; a loja de outra empresa não aparece (RLS).
func TestCarteiraLojaIDRob74(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Carteira Loja Id")
	outro, _ := h.empresa("Outra Carteira Loja Id")

	var minhas, deOutro []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&minhas)
	outro.do("GET", "/v1/lojas", nil).JSON(&deOutro)
	if len(minhas) == 0 || len(deOutro) == 0 {
		t.Fatalf("lojas: %v %v", minhas, deOutro)
	}
	minha := minhas[0]["id"].(string)
	alheia := deOutro[0]["id"].(string)
	const rota = "/v1/clientes/carteira-em-risco"

	for _, ruim := range []string{"abc", "1234", "loja-1", "00000000-0000"} {
		r := c.do("GET", rota+"?loja_id="+ruim, nil)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "loja_id") || !strings.Contains(string(r.Body), "Informe o id da loja.") {
			t.Fatalf("loja_id=%s: o corpo deveria apontar loja_id com «Informe o id da loja.»: %s", ruim, r.Body)
		}
	}

	// sem filtro, todas e a loja da empresa: 200, como antes
	expect(t, c.do("GET", rota, nil), 200)
	expect(t, c.do("GET", rota+"?loja_id=", nil), 200)
	expect(t, c.do("GET", rota+"?loja_id=todas", nil), 200)
	expect(t, c.do("GET", rota+"?loja_id="+minha, nil), 200)

	// id bem formado de outra empresa: a RLS esconde a loja, então «Loja inexistente.» (422), o mesmo de antes da ROB-74
	r := c.do("GET", rota+"?loja_id="+alheia, nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Loja inexistente.") {
		t.Fatalf("loja de outra empresa: %s", r.Body)
	}
}
