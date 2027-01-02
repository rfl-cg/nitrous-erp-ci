package app_test

import (
	"strings"
	"testing"
)

// sonda da revisão: o que a chave do envio guarda, e o que a repetição responde depois de o cliente mudar.
func TestSondaRevisaoEnvioGuardado(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Sonda Envio")
	x := montarVendas(t, a)
	r := a.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	corpo := map[string]any{"ids": []string{id}, "para": "sonda.envio@nitrous.test"}
	e := a.doChave("POST", "/v1/orcamentos/enviar", "sonda-0001", corpo)
	expect(t, e, 200)
	link, _ := e.M()["link"].(string)
	token := link[strings.LastIndex(link, "/")+1:]
	n := contar(t, h, `SELECT count(*) FROM chaves_idempotencia WHERE tenant_id = $1 AND position($2 in convert_from(resposta, 'UTF8')) > 0`, tenantDe(t, h, emailA), token)
	t.Logf("SONDA link=%t chaves com o token em claro=%d", link != "", n)
	n = contar(t, h, `SELECT count(*) FROM links_publicos WHERE tenant_id = $1 AND token_cifrado IS NOT NULL`, tenantDe(t, h, emailA))
	t.Logf("SONDA links com token cifrado=%d", n)
	t.Fatalf("SONDA fim (falha de propósito para mostrar o log)")
}
