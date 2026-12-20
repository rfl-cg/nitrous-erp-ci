package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// ROB-71: `loja_id` que não é um id deixa de valer como «sem filtro» (a loja ativa respondia 200 como se fosse a pedida).
// Vazio e id válido seguem como antes; o id de outra empresa continua passando pelas regras de tenant (RequireLoja/RLS).
func TestLojaIDMalformadoEh422(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Loja Id")
	outro, _ := h.empresa("Outra Empresa Loja Id")

	var minhas, deOutro []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&minhas)
	outro.do("GET", "/v1/lojas", nil).JSON(&deOutro)
	if len(minhas) == 0 || len(deOutro) == 0 {
		t.Fatalf("lojas: %v %v", minhas, deOutro)
	}
	minha := minhas[0]["id"].(string)
	alheia := deOutro[0]["id"].(string)

	// o que antes caía na loja ativa com 200: lista fiscal, configuração, numerações, cartas e alternativas com saldo
	for _, caminho := range rotasComLojaID(uuid.NewString()) {
		for _, ruim := range []string{"abc", "todas", "1234"} {
			r := c.do("GET", caminho+"?loja_id="+ruim, nil)
			expect(t, r, 422)
			if !strings.Contains(string(r.Body), "loja_id") {
				t.Fatalf("%s?loja_id=%s: o corpo deveria apontar loja_id: %s", caminho, ruim, r.Body)
			}
		}
	}

	// vazio e id válido: inalterados
	expect(t, c.do("GET", "/v1/fiscal/nfe", nil), 200)
	expect(t, c.do("GET", "/v1/fiscal/nfe?loja_id=", nil), 200)
	expect(t, c.do("GET", "/v1/fiscal/nfe?loja_id="+minha, nil), 200)
	expect(t, c.do("GET", "/v1/fiscal/config?loja_id="+minha, nil), 200)

	// id (bem formado) de outra empresa: nunca 5xx, nunca o erro de formato; as regras de tenant seguem como estavam
	r := c.do("GET", "/v1/fiscal/nfe?loja_id="+alheia, nil)
	if r.Status >= 500 || strings.Contains(string(r.Body), "Informe o id da loja.") {
		t.Fatalf("loja de outra empresa: %d %s", r.Status, r.Body)
	}
}

// rotasComLojaID são as 12 rotas do ROB-71 que aceitam ?loja_id=; produtoID entra na de alternativas com saldo.
func rotasComLojaID(produtoID string) []string {
	return []string{
		"/v1/fiscal/nfe", "/v1/fiscal/nfce", "/v1/fiscal/nfse", "/v1/fiscal/config", "/v1/fiscal/nfse/config",
		"/v1/fiscal/nfe/inutilizacoes", "/v1/fiscal/nfce/inutilizacoes", "/v1/fiscal/nfe/numeros-pulados", "/v1/fiscal/nfe-cartas",
		"/v1/fiscal/transacoes-pagamento/pix-inter", "/v1/fiscal/vinculo-pagamento/prontidao",
		"/v1/produtos/" + produtoID + "/alternativas-com-saldo",
	}
}
